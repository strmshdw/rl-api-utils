package replayfives

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"strings"
	"sync"

	"github.com/dank/rl-api-utils/internal/contracts"
	"github.com/dank/rl-api-utils/internal/web"
	"github.com/tetratelabs/wazero"
	"github.com/tetratelabs/wazero/api"
)

// Option configures an Extractor instance.
type Option func(*extractorOptions)

type extractorOptions struct {
	maxConcurrency    int
	fallbackDiskPaths []string
}

// WithMaxConcurrency sets the maximum number of concurrent WASM replay parses.
func WithMaxConcurrency(n int) Option {
	return func(o *extractorOptions) {
		if n > 0 {
			o.maxConcurrency = n
		}
	}
}

// WithFallbackDiskPaths overrides the fallback disk paths probed when embedded WASM is absent.
func WithFallbackDiskPaths(paths ...string) Option {
	return func(o *extractorOptions) {
		o.fallbackDiskPaths = append([]string(nil), paths...)
	}
}

// Extractor executes the pure-WASM rl_boxcars_v4.wasm module via wazero (zero CGO)
// to extract per-player Low Five / High Five counts and celebration event timestamps.
type Extractor struct {
	wasmBytes []byte
	sem       chan struct{}

	initOnce sync.Once
	initErr  error
	rt       wazero.Runtime
	compiled wazero.CompiledModule

	closeMu sync.RWMutex
	closed  bool
}

// NewEmbeddedExtractor loads rl_boxcars_v4.wasm from web.DistFS(), falling back to dev-mode disk paths.
// Returns ErrWASMUnavailable when the frontend dist assets have not been built/staged yet.
func NewEmbeddedExtractor(opts ...Option) (*Extractor, error) {
	cfg := extractorOptions{
		maxConcurrency:    defaultMaxConcurrency,
		fallbackDiskPaths: []string{devDiskWASMPath},
	}
	for _, opt := range opts {
		if opt != nil {
			opt(&cfg)
		}
	}

	if sub, err := web.DistFS(); err == nil {
		if data, readErr := fs.ReadFile(sub, embeddedWASMPath); readErr == nil && len(data) > 0 {
			return NewExtractorFromBytes(data, WithMaxConcurrency(cfg.maxConcurrency))
		}
	}

	for _, p := range cfg.fallbackDiskPaths {
		p = strings.TrimSpace(p)
		if p == "" {
			continue
		}
		if data, err := os.ReadFile(p); err == nil && len(data) > 0 {
			return NewExtractorFromBytes(data, WithMaxConcurrency(cfg.maxConcurrency))
		}
	}

	return nil, ErrWASMUnavailable
}

// NewExtractorFromFS loads a WASM binary at relPath from fsys.
func NewExtractorFromFS(fsys fs.FS, relPath string, opts ...Option) (*Extractor, error) {
	if fsys == nil || strings.TrimSpace(relPath) == "" {
		return nil, ErrWASMUnavailable
	}
	data, err := fs.ReadFile(fsys, relPath)
	if err != nil || len(data) == 0 {
		return nil, ErrWASMUnavailable
	}
	return NewExtractorFromBytes(data, opts...)
}

// NewExtractorFromBytes constructs an Extractor from raw rl_boxcars_v4.wasm bytes.
// Compilation is deferred lazily until the first ExtractFile / ExtractBytes call.
func NewExtractorFromBytes(wasmBytes []byte, opts ...Option) (*Extractor, error) {
	if len(wasmBytes) == 0 {
		return nil, ErrWASMUnavailable
	}
	cfg := extractorOptions{maxConcurrency: defaultMaxConcurrency}
	for _, opt := range opts {
		if opt != nil {
			opt(&cfg)
		}
	}
	copied := make([]byte, len(wasmBytes))
	copy(copied, wasmBytes)

	return &Extractor{
		wasmBytes: copied,
		sem:       make(chan struct{}, cfg.maxConcurrency),
	}, nil
}

func (e *Extractor) ensureCompiled() error {
	e.initOnce.Do(func() {
		rtCfg := wazero.NewRuntimeConfig().WithCloseOnContextDone(true)
		rt := wazero.NewRuntimeWithConfig(context.Background(), rtCfg)
		compiled, err := rt.CompileModule(context.Background(), e.wasmBytes)
		if err != nil {
			_ = rt.Close(context.Background())
			e.initErr = fmt.Errorf("%w: compile wasm: %v", ErrParseFailed, err)
			return
		}
		e.rt = rt
		e.compiled = compiled
	})
	return e.initErr
}

// ExtractFile reads a .replay file from disk and extracts its Low Five / High Five telemetry.
func (e *Extractor) ExtractFile(ctx context.Context, filePath string) (*contracts.MatchFivesPayload, error) {
	if e == nil {
		return nil, ErrWASMUnavailable
	}
	if ctx == nil {
		ctx = context.Background()
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}

	info, err := os.Stat(filePath)
	if err != nil {
		return nil, fmt.Errorf("stat replay file: %w", err)
	}
	if info.IsDir() || info.Size() <= 0 {
		return nil, fmt.Errorf("%w: replay file is empty or a directory", ErrParseFailed)
	}
	if info.Size() > maxReplayFileBytes {
		return nil, fmt.Errorf("%w: %d bytes", ErrReplayTooLarge, info.Size())
	}

	data, err := os.ReadFile(filePath)
	if err != nil {
		return nil, fmt.Errorf("read replay file: %w", err)
	}
	return e.ExtractBytes(ctx, data)
}

// ExtractBytes executes rl_boxcars_v4.wasm against raw .replay bytes in an isolated module instance
// whose linear memory is released immediately upon return.
func (e *Extractor) ExtractBytes(ctx context.Context, replayBytes []byte) (*contracts.MatchFivesPayload, error) {
	if e == nil {
		return nil, ErrWASMUnavailable
	}
	if ctx == nil {
		ctx = context.Background()
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if len(replayBytes) == 0 {
		return nil, fmt.Errorf("%w: empty replay input", ErrParseFailed)
	}
	if len(replayBytes) > maxReplayFileBytes {
		return nil, fmt.Errorf("%w: %d bytes", ErrReplayTooLarge, len(replayBytes))
	}

	select {
	case e.sem <- struct{}{}:
		defer func() { <-e.sem }()
	case <-ctx.Done():
		return nil, ctx.Err()
	}

	e.closeMu.RLock()
	defer e.closeMu.RUnlock()
	if e.closed {
		return nil, ErrExtractorClosed
	}

	if err := e.ensureCompiled(); err != nil {
		return nil, err
	}

	mod, err := e.rt.InstantiateModule(ctx, e.compiled, wazero.NewModuleConfig().WithName(""))
	if err != nil {
		return nil, fmt.Errorf("%w: instantiate wasm: %v", ErrParseFailed, err)
	}
	defer func() { _ = mod.Close(context.Background()) }()

	mem := mod.Memory()
	allocFn := mod.ExportedFunction("rlv_alloc")
	freeFn := mod.ExportedFunction("rlv_free")
	parseFn := mod.ExportedFunction("rlv_parse_replay")
	if mem == nil || allocFn == nil || freeFn == nil || parseFn == nil {
		return nil, fmt.Errorf("%w: missing required RLV4 exports", ErrParseFailed)
	}

	inLen := uint64(len(replayBytes))
	allocRes, err := allocFn.Call(ctx, inLen)
	if err != nil || len(allocRes) == 0 || allocRes[0] == 0 {
		if err != nil {
			return nil, fmt.Errorf("%w: rlv_alloc: %v", ErrParseFailed, err)
		}
		return nil, fmt.Errorf("%w: rlv_alloc returned null", ErrParseFailed)
	}
	inPtr := uint32(allocRes[0])
	defer func() {
		_, _ = freeFn.Call(context.Background(), uint64(inPtr), inLen)
	}()

	if !mem.Write(inPtr, replayBytes) {
		return nil, fmt.Errorf("%w: failed to write %d input bytes to WASM memory", ErrParseFailed, len(replayBytes))
	}

	parseRes, err := parseFn.Call(ctx, uint64(inPtr), inLen)
	if err != nil {
		return nil, fmt.Errorf("%w: rlv_parse_replay: %v", ErrParseFailed, err)
	}
	if len(parseRes) == 0 || parseRes[0] == 0 {
		msg := readWasmLastError(ctx, mod)
		if msg == "" {
			msg = "rlv_parse_replay returned null"
		}
		return nil, fmt.Errorf("%w: %s", ErrParseFailed, msg)
	}

	hdrPtr := uint32(parseRes[0])
	hdrBytes, ok := mem.Read(hdrPtr, rlv4HeaderSize)
	if !ok {
		return nil, fmt.Errorf("%w: out-of-bounds header read at %d", ErrInvalidHeader, hdrPtr)
	}
	hdr, err := DecodeRLV4Header(hdrBytes)
	if err != nil {
		return nil, err
	}
	defer func() {
		_, _ = freeFn.Call(context.Background(), uint64(hdrPtr), uint64(hdr.TotalByteLen))
	}()

	metaAddr := uint64(hdrPtr) + uint64(hdr.MetaJSONByteOffset)
	if metaAddr > uint64(^uint32(0)) || metaAddr+uint64(hdr.MetaJSONByteLen) > uint64(mem.Size()) {
		return nil, fmt.Errorf("%w: meta_json out of WASM memory bounds", ErrInvalidHeader)
	}
	metaBytes, ok := mem.Read(uint32(metaAddr), hdr.MetaJSONByteLen)
	if !ok {
		return nil, fmt.Errorf("%w: failed to read meta_json slice", ErrInvalidHeader)
	}
	metaCopy := make([]byte, len(metaBytes))
	copy(metaCopy, metaBytes)

	return DecodeMetaJSONToPayload(metaCopy)
}

func readWasmLastError(ctx context.Context, mod api.Module) string {
	ptrFn := mod.ExportedFunction("rlv_last_error_ptr")
	lenFn := mod.ExportedFunction("rlv_last_error_len")
	mem := mod.Memory()
	if ptrFn == nil || lenFn == nil || mem == nil {
		return ""
	}
	pRes, err := ptrFn.Call(ctx)
	if err != nil || len(pRes) == 0 {
		return ""
	}
	lRes, err := lenFn.Call(ctx)
	if err != nil || len(lRes) == 0 || lRes[0] == 0 {
		return ""
	}
	errBytes, ok := mem.Read(uint32(pRes[0]), uint32(lRes[0]))
	if !ok {
		return ""
	}
	return strings.TrimSpace(string(errBytes))
}

// Close releases the underlying wazero runtime and compiled module idempotently.
func (e *Extractor) Close(ctx context.Context) error {
	if e == nil {
		return nil
	}
	if ctx == nil {
		ctx = context.Background()
	}
	e.closeMu.Lock()
	defer e.closeMu.Unlock()
	if e.closed {
		return nil
	}
	e.closed = true
	if e.rt != nil {
		return e.rt.Close(ctx)
	}
	return nil
}

// IsUnavailable reports whether err indicates the embedded WASM binary is missing.
func IsUnavailable(err error) bool {
	return errors.Is(err, ErrWASMUnavailable)
}

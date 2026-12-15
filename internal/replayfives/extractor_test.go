package replayfives

import (
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"os"
	"testing"
	"testing/fstest"
)

func buildSyntheticRLV4Header(metaOffset, metaLen, totalLen uint32) []byte {
	hdr := rlvWasmHeader{
		Magic:              rlv4Magic,
		ABIVersion:         rlv4ABIVersion,
		CarSlotCount:       4,
		BoostPadCount:      34,
		FrameCount:         100,
		TickRateHz:         30.0,
		MetaJSONByteOffset: metaOffset,
		MetaJSONByteLen:    metaLen,
		TotalByteLen:       totalLen,
	}
	var buf bytes.Buffer
	_ = binary.Write(&buf, binary.LittleEndian, hdr)
	return buf.Bytes()
}

func TestDecodeRLV4Header_ValidAndErrors(t *testing.T) {
	valid := buildSyntheticRLV4Header(128, 256, 384)
	hdr, err := DecodeRLV4Header(valid)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if hdr.MetaJSONByteOffset != 128 || hdr.MetaJSONByteLen != 256 || hdr.TotalByteLen != 384 {
		t.Fatalf("unexpected header fields: %+v", hdr)
	}

	if _, err := DecodeRLV4Header(valid[:32]); !errors.Is(err, ErrInvalidHeader) {
		t.Fatalf("expected ErrInvalidHeader for short buffer, got %v", err)
	}

	badMagic := append([]byte(nil), valid...)
	badMagic[0] = 'X'
	if _, err := DecodeRLV4Header(badMagic); !errors.Is(err, ErrInvalidHeader) {
		t.Fatalf("expected ErrInvalidHeader for bad magic, got %v", err)
	}

	badBounds := buildSyntheticRLV4Header(300, 200, 384)
	if _, err := DecodeRLV4Header(badBounds); !errors.Is(err, ErrInvalidHeader) {
		t.Fatalf("expected ErrInvalidHeader for out-of-bounds meta_json, got %v", err)
	}
}

func TestDecodeMetaJSONToPayload_ExtractsAndNormalizes(t *testing.T) {
	raw := []byte(`{
		"match_guid": "MATCH-1",
		"players": [
			{"slot": 0, "name": "strmshdw", "unique_id": "76561198000000001", "team": 1, "low_fives": 0, "high_fives": 1},
			{"slot": 1, "name": "XanderBrendon", "unique_id": "epic-xyz", "team": 1, "low_fives": 2, "high_fives": 0},
			{"slot": 2, "name": "LegacyBot", "team": 0}
		],
		"events": [
			{"event_type": "goal", "timestamp": 73.66, "frame": 1164, "player_slot": 0, "player_name": "strmshdw", "team": 1},
			{"event_type": "low_five", "timestamp": 211.096, "frame": 3685, "player_slot": 1, "player_name": "XanderBrendon", "team": 1},
			{"event_type": "low_five", "timestamp": 76.105, "frame": 1220, "player_slot": 1, "player_name": "XanderBrendon", "team": 1},
			{"event_type": "low_five", "timestamp": 76.105, "frame": 1220, "player_slot": 1, "player_name": "XanderBrendon", "team": 1},
			{"event_type": "high_five", "timestamp": 300.5, "frame": 5000, "player_slot": 0}
		]
	}`)

	payload, err := DecodeMetaJSONToPayload(raw)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(payload.Players) != 3 {
		t.Fatalf("expected 3 players, got %d", len(payload.Players))
	}
	if payload.Players[0].HighFives != 1 || payload.Players[0].LowFives != 0 {
		t.Fatalf("unexpected strmshdw fives: %+v", payload.Players[0])
	}
	if payload.Players[1].LowFives != 2 || payload.Players[1].HighFives != 0 {
		t.Fatalf("unexpected XanderBrendon fives: %+v", payload.Players[1])
	}
	if payload.Players[2].LowFives != 0 || payload.Players[2].HighFives != 0 {
		t.Fatalf("expected legacy player with null counts to normalize to 0: %+v", payload.Players[2])
	}

	if len(payload.Events) != 3 {
		t.Fatalf("expected 3 deduplicated celebration events, got %d: %+v", len(payload.Events), payload.Events)
	}
	if payload.Events[0].Frame != 1220 || payload.Events[0].Type != "low_five" || payload.Events[0].PlayerID != "epic-xyz" {
		t.Fatalf("unexpected first sorted event: %+v", payload.Events[0])
	}
	if payload.Events[1].Frame != 3685 || payload.Events[1].Type != "low_five" {
		t.Fatalf("unexpected second sorted event: %+v", payload.Events[1])
	}
	if payload.Events[2].Frame != 5000 || payload.Events[2].Type != "high_five" || payload.Events[2].PlayerName != "strmshdw" || payload.Events[2].Team != 1 {
		t.Fatalf("unexpected third sorted event (resolved from slot): %+v", payload.Events[2])
	}
}

func TestExtractor_UnavailableFSAndClosedGuards(t *testing.T) {
	emptyFS := fstest.MapFS{}
	if _, err := NewExtractorFromFS(emptyFS, embeddedWASMPath); !errors.Is(err, ErrWASMUnavailable) {
		t.Fatalf("expected ErrWASMUnavailable for empty fs, got %v", err)
	}
	if !IsUnavailable(ErrWASMUnavailable) {
		t.Fatal("IsUnavailable should return true for ErrWASMUnavailable")
	}

	ext, err := NewExtractorFromBytes([]byte{0x00, 0x61, 0x73, 0x6d})
	if err != nil {
		t.Fatalf("unexpected init err: %v", err)
	}
	if err := ext.Close(context.Background()); err != nil {
		t.Fatalf("unexpected close err: %v", err)
	}
	if _, err := ext.ExtractBytes(context.Background(), []byte("abc")); !errors.Is(err, ErrExtractorClosed) {
		t.Fatalf("expected ErrExtractorClosed after Close, got %v", err)
	}
}

func TestExtractor_EmbeddedWASMExecution(t *testing.T) {
	var (
		ext *Extractor
		err error
	)
	if customWASM := os.Getenv("RLV_TEST_WASM_PATH"); customWASM != "" {
		raw, readErr := os.ReadFile(customWASM)
		if readErr != nil {
			t.Fatalf("read RLV_TEST_WASM_PATH %s: %v", customWASM, readErr)
		}
		ext, err = NewExtractorFromBytes(raw)
	} else {
		ext, err = NewEmbeddedExtractor()
	}
	if errors.Is(err, ErrWASMUnavailable) {
		t.Skip("embedded rl_boxcars_v4.wasm not staged in this unbuilt tree")
	}
	if err != nil {
		t.Fatalf("NewEmbeddedExtractor failed: %v", err)
	}
	defer func() { _ = ext.Close(context.Background()) }()

	// Invalid replay bytes must exercise wazero execution + rlv_last_error path cleanly.
	_, err = ext.ExtractBytes(context.Background(), []byte("not-a-valid-rocket-league-replay"))
	if !errors.Is(err, ErrParseFailed) {
		t.Fatalf("expected ErrParseFailed for corrupt replay bytes, got %v", err)
	}

	// If local real replay fixture exists, verify full end-to-end wazero parse succeeds cleanly.
	const samplePath = `C:\Users\strms\Downloads\2026_12_10_031_2v2_LOSS.replay`
	if _, statErr := os.Stat(samplePath); statErr == nil {
		payload, parseErr := ext.ExtractFile(context.Background(), samplePath)
		if parseErr != nil {
			t.Fatalf("ExtractFile on real replay failed: %v", parseErr)
		}
		if len(payload.Players) != 4 {
			t.Fatalf("expected 4 players from real replay, got %d", len(payload.Players))
		}
		if os.Getenv("RLV_TEST_ASSERT_FIVES") == "1" {
			foundXander := false
			for _, p := range payload.Players {
				if p.PlayerName == "XanderBrendon" {
					foundXander = true
					if p.LowFives != 2 || p.HighFives != 0 {
						t.Fatalf("expected XanderBrendon LF=2 HF=0, got %+v", p)
					}
				}
			}
			if !foundXander {
				t.Fatal("XanderBrendon not found in real replay players")
			}
			if len(payload.Events) != 2 || payload.Events[0].Frame != 1220 || payload.Events[1].Frame != 3685 || payload.Events[0].Type != "low_five" {
				t.Fatalf("unexpected real replay fives events: %+v", payload.Events)
			}
		}
	}
}

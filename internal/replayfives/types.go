package replayfives

import (
	"bytes"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strings"

	"github.com/dank/rl-api-utils/internal/contracts"
)

// Sentinel errors returned by the replayfives extractor package.
var (
	ErrWASMUnavailable = errors.New("replayfives: embedded rl_boxcars_v4.wasm not available")
	ErrInvalidHeader   = errors.New("replayfives: invalid RLV4 WASM header")
	ErrParseFailed     = errors.New("replayfives: WASM replay parse failed")
	ErrReplayTooLarge  = errors.New("replayfives: replay file exceeds maximum supported size")
	ErrExtractorClosed = errors.New("replayfives: extractor is closed")
)

const (
	embeddedWASMPath      = "viewer-sdk/wasm/rl_boxcars_v4.wasm"
	devDiskWASMPath       = "web/public/viewer-sdk/wasm/rl_boxcars_v4.wasm"
	rlv4HeaderSize        = 64
	rlv4ABIVersion        = 4
	maxReplayFileBytes    = 64 * 1024 * 1024
	defaultMaxConcurrency = 2
)

var rlv4Magic = [4]byte{'R', 'L', 'V', '4'}

// rlvWasmHeader mirrors wasm/boxcars_v4/src/soa_header.rs RlvWasmHeader (64 bytes, little-endian).
type rlvWasmHeader struct {
	Magic               [4]byte
	ABIVersion          uint16
	CarSlotCount        uint8
	BoostPadCount       uint8
	FrameCount          uint32
	TickRateHz          float32
	TimesByteOffset     uint32
	DeltasByteOffset    uint32
	BallKinByteOffset   uint32
	CarKinByteOffset    uint32
	CarStateByteOffset  uint32
	PadStateByteOffset  uint32
	GameStateByteOffset uint32
	MetaJSONByteOffset  uint32
	MetaJSONByteLen     uint32
	TotalByteLen        uint32
	Reserved            [8]byte
}

type wasmPlayerMeta struct {
	Slot      uint8   `json:"slot"`
	Name      string  `json:"name"`
	UniqueID  *string `json:"unique_id"`
	Team      uint8   `json:"team"`
	LowFives  *int    `json:"low_fives"`
	HighFives *int    `json:"high_fives"`
}

type wasmReplayEvent struct {
	EventType  string  `json:"event_type"`
	Timestamp  float64 `json:"timestamp"`
	Frame      int     `json:"frame"`
	PlayerSlot *uint8  `json:"player_slot"`
	PlayerName *string `json:"player_name"`
	Team       *uint8  `json:"team"`
}

type wasmMetaJSON struct {
	MatchGUID string            `json:"match_guid"`
	Players   []wasmPlayerMeta  `json:"players"`
	Events    []wasmReplayEvent `json:"events"`
}

// DecodeRLV4Header validates and decodes the 64-byte RLV4 WASM output header.
func DecodeRLV4Header(buf []byte) (rlvWasmHeader, error) {
	var hdr rlvWasmHeader
	if len(buf) < rlv4HeaderSize {
		return hdr, fmt.Errorf("%w: buffer length %d < %d", ErrInvalidHeader, len(buf), rlv4HeaderSize)
	}
	if err := binary.Read(bytes.NewReader(buf[:rlv4HeaderSize]), binary.LittleEndian, &hdr); err != nil {
		return hdr, fmt.Errorf("%w: %v", ErrInvalidHeader, err)
	}
	if hdr.Magic != rlv4Magic {
		return hdr, fmt.Errorf("%w: unexpected magic %q", ErrInvalidHeader, string(hdr.Magic[:]))
	}
	if hdr.ABIVersion != rlv4ABIVersion {
		return hdr, fmt.Errorf("%w: unsupported ABI version %d", ErrInvalidHeader, hdr.ABIVersion)
	}
	if hdr.TotalByteLen < rlv4HeaderSize {
		return hdr, fmt.Errorf("%w: total_byte_len %d < %d", ErrInvalidHeader, hdr.TotalByteLen, rlv4HeaderSize)
	}
	metaEnd := uint64(hdr.MetaJSONByteOffset) + uint64(hdr.MetaJSONByteLen)
	if metaEnd > uint64(hdr.TotalByteLen) {
		return hdr, fmt.Errorf("%w: meta_json range [%d..%d) exceeds total %d", ErrInvalidHeader, hdr.MetaJSONByteOffset, metaEnd, hdr.TotalByteLen)
	}
	return hdr, nil
}

// DecodeMetaJSONToPayload parses the RLV4 meta_json payload into a normalized MatchFivesPayload.
func DecodeMetaJSONToPayload(metaJSON []byte) (*contracts.MatchFivesPayload, error) {
	var meta wasmMetaJSON
	if err := json.Unmarshal(metaJSON, &meta); err != nil {
		return nil, fmt.Errorf("%w: unmarshal meta_json: %v", ErrParseFailed, err)
	}

	slotToIdx := make(map[uint8]int, len(meta.Players))
	nameToIdx := make(map[string]int, len(meta.Players))
	players := make([]contracts.MatchPlayerFivesInput, 0, len(meta.Players))

	for _, p := range meta.Players {
		name := strings.TrimSpace(p.Name)
		uid := ""
		if p.UniqueID != nil {
			uid = strings.TrimSpace(*p.UniqueID)
		}
		lf := 0
		if p.LowFives != nil && *p.LowFives > 0 {
			lf = *p.LowFives
		}
		hf := 0
		if p.HighFives != nil && *p.HighFives > 0 {
			hf = *p.HighFives
		}
		idx := len(players)
		players = append(players, contracts.MatchPlayerFivesInput{
			PlayerID:   uid,
			PlayerName: name,
			Team:       int(p.Team),
			LowFives:   lf,
			HighFives:  hf,
		})
		slotToIdx[p.Slot] = idx
		if lower := strings.ToLower(name); lower != "" {
			if _, exists := nameToIdx[lower]; !exists {
				nameToIdx[lower] = idx
			}
		}
	}

	type eventKey struct {
		evType string
		frame  int
		name   string
	}
	seen := make(map[eventKey]struct{})
	events := make([]contracts.FivesEvent, 0)
	evLowCounts := make(map[int]int)
	evHighCounts := make(map[int]int)

	for _, ev := range meta.Events {
		evType := strings.ToLower(strings.TrimSpace(ev.EventType))
		if evType != "low_five" && evType != "high_five" {
			continue
		}

		pName := ""
		if ev.PlayerName != nil {
			pName = strings.TrimSpace(*ev.PlayerName)
		}
		pID := ""
		team := 0
		if ev.Team != nil {
			team = int(*ev.Team)
		}

		matchedIdx := -1
		if ev.PlayerSlot != nil {
			if idx, ok := slotToIdx[*ev.PlayerSlot]; ok {
				matchedIdx = idx
			}
		}
		if matchedIdx < 0 && pName != "" {
			if idx, ok := nameToIdx[strings.ToLower(pName)]; ok {
				matchedIdx = idx
			}
		}
		if matchedIdx >= 0 {
			mp := players[matchedIdx]
			if pName == "" {
				pName = mp.PlayerName
			}
			if pID == "" {
				pID = mp.PlayerID
			}
			if ev.Team == nil {
				team = mp.Team
			}
		}

		key := eventKey{evType: evType, frame: ev.Frame, name: strings.ToLower(pName)}
		if _, dup := seen[key]; dup {
			continue
		}
		seen[key] = struct{}{}

		ts := ev.Timestamp
		if ts < 0 {
			ts = 0
		}
		events = append(events, contracts.FivesEvent{
			Type:             evType,
			TimestampSeconds: ts,
			Frame:            ev.Frame,
			PlayerName:       pName,
			PlayerID:         pID,
			Team:             team,
		})

		if matchedIdx >= 0 {
			if evType == "low_five" {
				evLowCounts[matchedIdx]++
			} else {
				evHighCounts[matchedIdx]++
			}
		}
	}

	for idx, cnt := range evLowCounts {
		if cnt > players[idx].LowFives {
			players[idx].LowFives = cnt
		}
	}
	for idx, cnt := range evHighCounts {
		if cnt > players[idx].HighFives {
			players[idx].HighFives = cnt
		}
	}

	sort.Slice(events, func(i, j int) bool {
		if events[i].Frame != events[j].Frame {
			return events[i].Frame < events[j].Frame
		}
		if events[i].TimestampSeconds != events[j].TimestampSeconds {
			return events[i].TimestampSeconds < events[j].TimestampSeconds
		}
		if events[i].PlayerName != events[j].PlayerName {
			return events[i].PlayerName < events[j].PlayerName
		}
		return events[i].Type < events[j].Type
	})

	return &contracts.MatchFivesPayload{
		Players: players,
		Events:  events,
	}, nil
}

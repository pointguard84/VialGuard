package main

import (
	"bytes"
	"encoding/binary"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
)

const (
	AppVersion           = "1.0.0"
	EmbeddedConfigMagic  = "VIALGUARD_CFG_V1" // 16 bytes
	EmbeddedConfigFooter = "VGCFGEND"         // 8 bytes
	MaxEmbeddedCfgBytes  = 256 * 1024
)

type PotionRule struct {
	Enabled            bool    `json:"enabled"`
	Key                string  `json:"key"`
	ThresholdMode      string  `json:"thresholdMode"`
	ThresholdValue     float64 `json:"thresholdValue"`
	CooldownMinMs      int     `json:"cooldownMinMs"`
	CooldownMaxMs      int     `json:"cooldownMaxMs"`
	ReactionDelayMinMs int     `json:"reactionDelayMinMs"`
	ReactionDelayMaxMs int     `json:"reactionDelayMaxMs"`
	KeyHoldMinMs       int     `json:"keyHoldMinMs"`
	KeyHoldMaxMs       int     `json:"keyHoldMaxMs"`
}

type RoiRect struct {
	X      int `json:"x"`
	Y      int `json:"y"`
	Width  int `json:"width"`
	Height int `json:"height"`
}

type RecognitionConfig struct {
	PreprocessMode     string   `json:"preprocessMode"`
	LifeKeywords       []string `json:"lifeKeywords"`
	ManaKeywords       []string `json:"manaKeywords"`
	DiffThreshold      float64  `json:"diffThreshold"`
	PollIntervalMs     int      `json:"pollIntervalMs"`
	AllowSwappedOrder  bool     `json:"allowSwappedOrder"`
	OcrNoiseCorrection bool     `json:"ocrNoiseCorrection"`
}

type UpdaterConfig struct {
	CurrentVersion string `json:"currentVersion"`
	ExeAssetName   string `json:"exeAssetName"`
}

type AppConfig struct {
	ProfileName       string            `json:"profileName"`
	TargetProcess     string            `json:"targetProcess"`
	TargetWindowTitle string            `json:"targetWindowTitle"`
	PauseOnFocusLoss  bool              `json:"pauseOnFocusLoss"`
	EmergencyStopKey  string            `json:"emergencyStopKey"`
	LifeRule          PotionRule        `json:"lifeRule"`
	ManaRule          PotionRule        `json:"manaRule"`
	ROI               RoiRect           `json:"roi"`
	Recognition       RecognitionConfig `json:"recognition"`
	Updater           UpdaterConfig     `json:"updater"`
}

func DefaultConfig() AppConfig {
	return AppConfig{
		ProfileName:       "Standard-Profil",
		TargetProcess:     "MeinSpiel.exe",
		TargetWindowTitle: "Mein Spiel",
		PauseOnFocusLoss:  true,
		EmergencyStopKey:  "F12",
		LifeRule: PotionRule{
			Enabled:            true,
			Key:                "1",
			ThresholdMode:      "percent",
			ThresholdValue:     55,
			CooldownMinMs:      1150,
			CooldownMaxMs:      1650,
			ReactionDelayMinMs: 38,
			ReactionDelayMaxMs: 118,
			KeyHoldMinMs:       28,
			KeyHoldMaxMs:       72,
		},
		ManaRule: PotionRule{
			Enabled:            true,
			Key:                "2",
			ThresholdMode:      "percent",
			ThresholdValue:     35,
			CooldownMinMs:      1400,
			CooldownMaxMs:      2100,
			ReactionDelayMinMs: 45,
			ReactionDelayMaxMs: 135,
			KeyHoldMinMs:       30,
			KeyHoldMaxMs:       76,
		},
		ROI: RoiRect{
			X:      24,
			Y:      22,
			Width:  248,
			Height: 112,
		},
		Recognition: RecognitionConfig{
			PreprocessMode:     "adaptive-contrast",
			LifeKeywords:       []string{"life", "leben", "hp", "lp", "health"},
			ManaKeywords:       []string{"mana", "mp", "magicka", "sp"},
			DiffThreshold:      2.5,
			PollIntervalMs:     25,
			AllowSwappedOrder:  true,
			OcrNoiseCorrection: true,
		},
		Updater: UpdaterConfig{
			CurrentVersion: AppVersion,
			ExeAssetName:   "VialGuard.exe",
		},
	}
}

// ExtractEmbeddedConfig reads a live JSON config trailer appended to the end of VialGuard.exe.
// Binary format: [16-byte magic "VIALGUARD_CFG_V1"][4-byte uint32 BE jsonLen][UTF-8 JSON][4-byte uint32 BE jsonLen][8-byte footer "VGCFGEND"]
func ExtractEmbeddedConfig(exeBytes []byte) (AppConfig, error) {
	footer := []byte(EmbeddedConfigFooter)
	magic := []byte(EmbeddedConfigMagic)
	minTrailerLen := len(magic) + 4 + 4 + len(footer)
	if len(exeBytes) < minTrailerLen {
		return AppConfig{}, errors.New("binary too short for config trailer")
	}
	if !bytes.Equal(exeBytes[len(exeBytes)-len(footer):], footer) {
		return AppConfig{}, errors.New("no embedded config footer")
	}

	lenOffset := len(exeBytes) - len(footer) - 4
	payloadLen := int(binary.BigEndian.Uint32(exeBytes[lenOffset : lenOffset+4]))
	if payloadLen <= 0 || payloadLen > MaxEmbeddedCfgBytes {
		return AppConfig{}, errors.New("invalid embedded config length")
	}

	payloadStart := lenOffset - payloadLen
	headerStart := payloadStart - 4 - len(magic)
	if headerStart < 0 {
		return AppConfig{}, errors.New("corrupt embedded config header bounds")
	}
	if !bytes.Equal(exeBytes[headerStart:headerStart+len(magic)], magic) {
		return AppConfig{}, errors.New("invalid embedded config magic")
	}
	headerLen := int(binary.BigEndian.Uint32(exeBytes[headerStart+len(magic) : payloadStart]))
	if headerLen != payloadLen {
		return AppConfig{}, errors.New("mismatched embedded config length")
	}

	cfg := DefaultConfig()
	if err := json.Unmarshal(exeBytes[payloadStart:lenOffset], &cfg); err != nil {
		return AppConfig{}, err
	}
	normalizeConfig(&cfg)
	return cfg, nil
}

func normalizeConfig(cfg *AppConfig) {
	def := DefaultConfig()
	if cfg.Updater.CurrentVersion == "" {
		cfg.Updater.CurrentVersion = def.Updater.CurrentVersion
	}
	if cfg.Updater.ExeAssetName == "" {
		cfg.Updater.ExeAssetName = def.Updater.ExeAssetName
	}
	if cfg.ROI.Width < 16 {
		cfg.ROI.Width = def.ROI.Width
	}
	if cfg.ROI.Height < 16 {
		cfg.ROI.Height = def.ROI.Height
	}
	if cfg.Recognition.PollIntervalMs < 10 {
		cfg.Recognition.PollIntervalMs = 25
	}
	if len(cfg.Recognition.LifeKeywords) == 0 {
		cfg.Recognition.LifeKeywords = def.Recognition.LifeKeywords
	}
	if len(cfg.Recognition.ManaKeywords) == 0 {
		cfg.Recognition.ManaKeywords = def.Recognition.ManaKeywords
	}
	if cfg.LifeRule.ThresholdMode == "" {
		cfg.LifeRule.ThresholdMode = "percent"
	}
	if cfg.ManaRule.ThresholdMode == "" {
		cfg.ManaRule.ThresholdMode = "percent"
	}
}

func ConfigFilePath() string {
	exePath, err := os.Executable()
	if err != nil {
		return "config.json"
	}
	return filepath.Join(filepath.Dir(exePath), "config.json")
}

func LoadConfig() AppConfig {
	cfgPath := ConfigFilePath()
	if raw, err := os.ReadFile(cfgPath); err == nil {
		cfg := DefaultConfig()
		if json.Unmarshal(raw, &cfg) == nil {
			normalizeConfig(&cfg)
			return cfg
		}
	}

	if exePath, err := os.Executable(); err == nil {
		if exeBytes, err := os.ReadFile(exePath); err == nil {
			if embedded, err := ExtractEmbeddedConfig(exeBytes); err == nil {
				_ = SaveConfig(embedded)
				return embedded
			}
		}
	}

	cfg := DefaultConfig()
	_ = SaveConfig(cfg)
	return cfg
}

func SaveConfig(cfg AppConfig) error {
	normalizeConfig(&cfg)
	data, err := json.MarshalIndent(cfg, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(ConfigFilePath(), data, 0644)
}

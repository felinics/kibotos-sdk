package contract

import (
	"fmt"
	"os"
	"slices"

	"gopkg.in/yaml.v3"
)

// Channel is the WebSocket contract.
type Channel struct {
	Name       string   // the key of the channel, "service"
	Path       string   // the path of the handshake
	Operations []string // receiveData, receiveHalfClose, sendData, sendEof
	Opcodes    map[string]byte
	MaxData    int
	MaxReason  int
}

func loadChannel(path string) (*Channel, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var document struct {
		Channels map[string]struct {
			Address string         `yaml:"address"`
			Limits  map[string]int `yaml:"x-limits"`
		} `yaml:"channels"`
		Operations map[string]struct {
			Action string `yaml:"action"`
		} `yaml:"operations"`
		Components struct {
			Messages map[string]struct {
				Opcode byte `yaml:"x-opcode"`
			} `yaml:"messages"`
		} `yaml:"components"`
	}
	if err := yaml.Unmarshal(data, &document); err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	if len(document.Channels) != 1 {
		return nil, fmt.Errorf("%s: this server implements one channel, the contract has %d", path, len(document.Channels))
	}
	channel := &Channel{Opcodes: map[string]byte{}}
	for name, value := range document.Channels {
		channel.Name, channel.Path = name, value.Address
		channel.MaxData = value.Limits["maxDataPayloadBytes"]
		channel.MaxReason = value.Limits["closeReasonMaxBytes"]
	}
	for name := range document.Operations {
		channel.Operations = append(channel.Operations, name)
	}
	slices.Sort(channel.Operations)
	for name, message := range document.Components.Messages {
		channel.Opcodes[name] = message.Opcode
	}
	if channel.MaxData == 0 || channel.MaxReason == 0 {
		return nil, fmt.Errorf("%s: the channel names no limits", path)
	}
	return channel, nil
}

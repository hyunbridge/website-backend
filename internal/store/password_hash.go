package store

import (
	"crypto/rand"
	"crypto/subtle"
	"encoding/base64"
	"fmt"
	"strconv"
	"strings"

	"golang.org/x/crypto/argon2"
)

const (
	argon2MemoryKiB           uint32 = 64 * 1024
	argon2Iterations          uint32 = 3
	argon2Parallelism         uint8  = 2
	argon2SaltLen                    = 16
	argon2KeyLen                     = 32
	maxArgon2MemoryKiB        uint32 = 256 * 1024
	maxArgon2Iterations       uint32 = 10
	maxArgon2Parallelism      uint8  = 8
	fallbackAdminPasswordHash        = "$argon2id$v=19$m=65536,t=3,p=2$ZmFsbGJhY2stc2FsdC0wMQ$E0a/7/+vB46LJaQB8AWt1LEEejtu3gRv8n+ouxzva7s"
)

var argon2Encoding = base64.RawStdEncoding

type argon2idConfig struct {
	memory      uint32
	iterations  uint32
	parallelism uint8
}

func hashPasswordArgon2id(password string) (string, error) {
	if password == "" || strings.TrimSpace(password) == "" {
		return "", fmt.Errorf("password is required")
	}

	salt := make([]byte, argon2SaltLen)
	if _, err := rand.Read(salt); err != nil {
		return "", fmt.Errorf("generate salt: %w", err)
	}

	hash := argon2.IDKey(
		[]byte(password),
		salt,
		argon2Iterations,
		argon2MemoryKiB,
		argon2Parallelism,
		argon2KeyLen,
	)

	return fmt.Sprintf(
		"$argon2id$v=%d$m=%d,t=%d,p=%d$%s$%s",
		argon2.Version,
		argon2MemoryKiB,
		argon2Iterations,
		argon2Parallelism,
		argon2Encoding.EncodeToString(salt),
		argon2Encoding.EncodeToString(hash),
	), nil
}

func verifyPasswordArgon2id(encodedHash string, password string) bool {
	config, salt, expectedHash, ok := decodeArgon2idHash(encodedHash)
	if !ok {
		return false
	}

	computedHash := argon2.IDKey(
		[]byte(password),
		salt,
		config.iterations,
		config.memory,
		config.parallelism,
		uint32(len(expectedHash)),
	)

	return subtle.ConstantTimeCompare(computedHash, expectedHash) == 1
}

func decodeArgon2idHash(encodedHash string) (argon2idConfig, []byte, []byte, bool) {
	trimmed := strings.TrimSpace(encodedHash)
	if trimmed == "" {
		return argon2idConfig{}, nil, nil, false
	}

	parts := strings.Split(trimmed, "$")
	if len(parts) != 6 || parts[0] != "" || parts[1] != "argon2id" {
		return argon2idConfig{}, nil, nil, false
	}

	versionPart := strings.TrimPrefix(parts[2], "v=")
	version, err := strconv.Atoi(versionPart)
	if err != nil || version != argon2.Version {
		return argon2idConfig{}, nil, nil, false
	}

	config, ok := parseArgon2idConfig(parts[3])
	if !ok {
		return argon2idConfig{}, nil, nil, false
	}

	salt, err := argon2Encoding.DecodeString(parts[4])
	if err != nil || len(salt) == 0 {
		return argon2idConfig{}, nil, nil, false
	}
	hash, err := argon2Encoding.DecodeString(parts[5])
	if err != nil || len(hash) == 0 {
		return argon2idConfig{}, nil, nil, false
	}

	return config, salt, hash, true
}

func parseArgon2idConfig(raw string) (argon2idConfig, bool) {
	config := argon2idConfig{}
	pairs := strings.Split(raw, ",")
	if len(pairs) != 3 {
		return argon2idConfig{}, false
	}

	seen := map[string]bool{}
	for _, pair := range pairs {
		key, value, ok := strings.Cut(pair, "=")
		if !ok {
			return argon2idConfig{}, false
		}
		key = strings.TrimSpace(key)
		value = strings.TrimSpace(value)
		if key == "" || value == "" || seen[key] {
			return argon2idConfig{}, false
		}
		seen[key] = true

		parsed, err := strconv.ParseUint(value, 10, 32)
		if err != nil || parsed == 0 {
			return argon2idConfig{}, false
		}

		switch key {
		case "m":
			config.memory = uint32(parsed)
		case "t":
			config.iterations = uint32(parsed)
		case "p":
			if parsed > 255 {
				return argon2idConfig{}, false
			}
			config.parallelism = uint8(parsed)
		default:
			return argon2idConfig{}, false
		}
	}

	if config.memory == 0 || config.iterations == 0 || config.parallelism == 0 {
		return argon2idConfig{}, false
	}
	if config.memory > maxArgon2MemoryKiB || config.iterations > maxArgon2Iterations || config.parallelism > maxArgon2Parallelism {
		return argon2idConfig{}, false
	}

	return config, true
}

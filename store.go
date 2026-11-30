package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"time"
)

type Store struct {
	dir  string
	path string
}

func OpenStore(dir string) (*Store, error) {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, fmt.Errorf("创建数据目录 %s 失败: %w", dir, err)
	}
	_ = os.Chmod(dir, 0o700)
	return &Store{dir: dir, path: filepath.Join(dir, "db.json")}, nil
}

func (s *Store) Load() (*DB, bool, error) {
	data, err := os.ReadFile(s.path)
	if errors.Is(err, os.ErrNotExist) {
		return newDB(), true, nil
	}
	if err != nil {
		return nil, false, fmt.Errorf("读取 %s 失败: %w", s.path, err)
	}
	var db DB
	if err := json.Unmarshal(data, &db); err != nil {
		return nil, false, fmt.Errorf("解析 %s 失败: %w", s.path, err)
	}
	if db.Version == 0 {
		db.Version = 1
	}
	return &db, false, nil
}

func newDB() *DB {
	now := time.Now()
	return &DB{
		Version:       1,
		SessionSecret: randHexN(32),
		CreatedAt:     now,
		UpdatedAt:     now,
		Settings: Settings{
			DNS:                 []string{"114.114.114.114", "2400:3200::1"},
			ClientAllowedIPs:    []string{"0.0.0.0/0", "::/0"},
			PersistentKeepalive: 25,
			V4CIDR:              "192.168.54.0/24",
			V6Prefix:            "fd23:23:24::/64",
			UsePSK:              true,
		},
		Accounts: []*Account{},
	}
}

func (s *Store) Save(db *DB) error {
	db.UpdatedAt = time.Now()
	data, err := json.MarshalIndent(db, "", "  ")
	if err != nil {
		return err
	}
	tmp := s.path + ".tmp"
	if err := os.WriteFile(tmp, data, 0o600); err != nil {
		return fmt.Errorf("写入 %s 失败: %w", tmp, err)
	}
	_ = os.Chmod(tmp, 0o600)
	if old, err := os.ReadFile(s.path); err == nil {
		_ = os.WriteFile(s.path+".bak", old, 0o600)
	}
	if err := os.Rename(tmp, s.path); err != nil {
		return fmt.Errorf("保存 %s 失败: %w", s.path, err)
	}
	return nil
}

package cli

import (
	"fmt"
	"maps"
	"strings"
)

// KeyValues is a repeatable `-flag key=value` flag.
type KeyValues map[string]string

func (kv *KeyValues) String() string {
	if kv == nil || *kv == nil {
		return ""
	}
	parts := make([]string, 0, len(*kv))
	for k, v := range *kv {
		parts = append(parts, k+"="+v)
	}
	return strings.Join(parts, ",")
}

func (kv *KeyValues) Set(s string) error {
	k, v, ok := strings.Cut(s, "=")
	if !ok || k == "" {
		return fmt.Errorf("want key=value, got %q", s)
	}
	if *kv == nil {
		*kv = map[string]string{}
	}
	(*kv)[k] = v
	return nil
}

// Map returns a copy, nil when empty.
func (kv KeyValues) Map() map[string]string {
	if len(kv) == 0 {
		return nil
	}
	return maps.Clone(kv)
}

// Strings is a repeatable string flag.
type Strings []string

func (s *Strings) String() string     { return strings.Join(*s, ",") }
func (s *Strings) Set(v string) error { *s = append(*s, v); return nil }

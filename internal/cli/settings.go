package cli

import (
	"bytes"
	"encoding/json"
	"errors"
	"reflect"
	"regexp"
	"slices"
)

// Settings files belong to the user, so edits must keep the key order that a Go map would lose.
type orderedObject []member

type member struct {
	key   string
	value json.RawMessage
}

func (o *orderedObject) UnmarshalJSON(data []byte) error {
	*o = nil
	if string(data) == "null" {
		return nil
	}
	d := json.NewDecoder(bytes.NewReader(data))
	if start, err := d.Token(); err != nil || start != json.Delim('{') {
		return errors.New("expected a JSON object")
	}
	for d.More() {
		key, err := d.Token()
		if err != nil {
			return err
		}
		var value json.RawMessage
		if err := d.Decode(&value); err != nil {
			return err
		}
		*o = append(*o, member{key.(string), value})
	}
	return nil
}

func (o orderedObject) MarshalJSON() ([]byte, error) {
	var b bytes.Buffer
	b.WriteByte('{')
	for i, m := range o {
		if i > 0 {
			b.WriteByte(',')
		}
		key, err := encode(m.key, "")
		if err != nil {
			return nil, err
		}
		b.Write(key)
		b.WriteByte(':')
		b.Write(m.value)
	}
	b.WriteByte('}')
	return b.Bytes(), nil
}

// json.Marshal would rewrite characters such as > and & in the user's own shell commands.
func encode(value any, indent string) ([]byte, error) {
	var b bytes.Buffer
	e := json.NewEncoder(&b)
	e.SetEscapeHTML(false)
	e.SetIndent("", indent)
	err := e.Encode(value)
	return b.Bytes(), err
}

func (o orderedObject) decode(key string, dst any) error {
	for _, m := range o {
		if m.key == key {
			return json.Unmarshal(m.value, dst)
		}
	}
	return nil
}

func (o *orderedObject) set(key string, value any) error {
	raw, err := encode(value, "")
	if err != nil {
		return err
	}
	for i := range *o {
		if (*o)[i].key == key {
			(*o)[i].value = raw
			return nil
		}
	}
	*o = append(*o, member{key, raw})
	return nil
}

func editSettings(before []byte, edits ...func(*orderedObject) error) ([]byte, error) {
	source := before
	if len(bytes.TrimSpace(source)) == 0 {
		source = []byte("{}")
	}
	var settings orderedObject
	if err := json.Unmarshal(source, &settings); err != nil {
		return nil, err
	}
	for _, edit := range edits {
		if err := edit(&settings); err != nil {
			return nil, err
		}
	}
	after, err := encode(settings, "  ")
	if err != nil {
		return nil, err
	}
	var was, is any
	if err := errors.Join(json.Unmarshal(source, &was), json.Unmarshal(after, &is)); err != nil {
		return nil, err
	}
	if reflect.DeepEqual(was, is) {
		return before, nil
	}
	return after, nil
}

var ownHook = regexp.MustCompile(`(^|/)rhap context( --hook)?$`)

func (h shippedHook) install(settings *orderedObject) error {
	var hooks orderedObject
	var groups []orderedObject
	if err := errors.Join(settings.decode("hooks", &hooks), hooks.decode(h.event, &groups)); err != nil {
		return err
	}
	found := false
	for i := range groups {
		var entries []orderedObject
		if err := groups[i].decode("hooks", &entries); err != nil {
			return err
		}
		changed := false
		for j := range entries {
			var command string
			if entries[j].decode("command", &command) != nil || !ownHook.MatchString(command) {
				continue
			}
			for _, m := range h.entry {
				if err := entries[j].set(m.key, m.value); err != nil {
					return err
				}
			}
			changed = true
		}
		if changed {
			found = true
			if err := groups[i].set("hooks", entries); err != nil {
				return err
			}
		}
	}
	if !found {
		var group orderedObject
		if err := group.set("hooks", []orderedObject{h.entry}); err != nil {
			return err
		}
		groups = append(groups, group)
	}
	if err := hooks.set(h.event, groups); err != nil {
		return err
	}
	return settings.set("hooks", hooks)
}

func allow(rules []string) func(*orderedObject) error {
	return func(settings *orderedObject) error {
		var permissions orderedObject
		var allowed []string
		if err := errors.Join(settings.decode("permissions", &permissions), permissions.decode("allow", &allowed)); err != nil {
			return err
		}
		for _, rule := range rules {
			if !slices.Contains(allowed, rule) {
				allowed = append(allowed, rule)
			}
		}
		if err := permissions.set("allow", allowed); err != nil {
			return err
		}
		return settings.set("permissions", permissions)
	}
}

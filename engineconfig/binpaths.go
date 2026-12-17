package engineconfig

import (
	"errors"
	"fmt"
	"net/url"
	"regexp"
	"runtime"
	"sort"
	"strings"

	"gopkg.in/yaml.v3"
)

const (
	maximumDownloadURLBytes = 2048
	binaryProgramKey        = "program"
	binaryDownloadKey       = "download"
	binaryChecksumKey       = "checksum"
	binaryZipTypeKey        = "ziptype"
	binaryVersionArgsKey    = "version_args"
	binaryVersionRegexKey   = "version_regex"
)

// BinaryEntry holds optional metadata for a platform-specific executable.
type BinaryEntry map[string]any

// BinaryPaths maps GOOS_GOARCH platform keys to legacy paths or binary entries.
// String values remain supported as the legacy path-only form.
type BinaryPaths map[string]any

// UnmarshalYAML accepts legacy path strings or structured binary entries per platform.
func (paths *BinaryPaths) UnmarshalYAML(node *yaml.Node) error {
	if node == nil || node.Tag == "!!null" {
		*paths = nil
		return nil
	}
	if node.Kind != yaml.MappingNode {
		return &EngineFieldError{Field: "binary_path", Err: errors.New("must be a platform mapping")}
	}

	parsed := make(BinaryPaths, len(node.Content)/2)
	for index := 0; index+1 < len(node.Content); index += 2 {
		key, value := node.Content[index], node.Content[index+1]
		if key.Kind != yaml.ScalarNode || key.Tag != "!!str" || strings.TrimSpace(key.Value) == "" {
			return &EngineFieldError{Field: "binary_path", Err: errors.New("platform keys must be non-empty strings")}
		}
		platform := strings.TrimSpace(key.Value)
		field := "binary_path." + platform
		if _, exists := parsed[platform]; exists {
			return &EngineFieldError{Field: field, Err: errors.New("duplicate platform entry")}
		}
		switch value.Kind {
		case yaml.ScalarNode:
			if value.Tag != "!!str" {
				return &EngineFieldError{Field: field, Err: errors.New("must be a path string or binary entry")}
			}
			parsed[platform] = value.Value
		case yaml.MappingNode:
			entry, err := parseBinaryEntry(value, field)
			if err != nil {
				return err
			}
			parsed[platform] = entry
		default:
			return &EngineFieldError{Field: field, Err: errors.New("must be a path string or binary entry")}
		}
	}
	*paths = parsed
	return nil
}

func parseBinaryEntry(node *yaml.Node, field string) (BinaryEntry, error) {
	entry := make(BinaryEntry, len(node.Content)/2)
	for index := 0; index+1 < len(node.Content); index += 2 {
		key, value := node.Content[index], node.Content[index+1]
		if key.Kind != yaml.ScalarNode || key.Tag != "!!str" {
			return nil, &EngineFieldError{Field: field, Err: errors.New("binary entry keys must be strings")}
		}
		name := strings.TrimSpace(key.Value)
		if _, exists := entry[name]; exists {
			return nil, &EngineFieldError{Field: field + "." + name, Err: errors.New("duplicate field")}
		}
		switch name {
		case binaryProgramKey, binaryDownloadKey, binaryChecksumKey, binaryZipTypeKey, binaryVersionRegexKey:
			if value.Tag == "!!null" && name != binaryProgramKey {
				entry[name] = ""
				continue
			}
			if value.Kind != yaml.ScalarNode || value.Tag != "!!str" {
				return nil, &EngineFieldError{Field: field + "." + name, Err: errors.New("must be a string")}
			}
			entry[name] = value.Value
		case binaryVersionArgsKey:
			args, err := parseVersionArgs(value)
			if err != nil {
				return nil, &EngineFieldError{Field: field + "." + name, Err: err}
			}
			entry[name] = args
		default:
			return nil, &EngineFieldError{Field: field + "." + name, Err: fmt.Errorf("unknown field %q", name)}
		}
	}
	return entry, nil
}

func parseVersionArgs(node *yaml.Node) ([]string, error) {
	if node.Tag == "!!null" {
		return nil, nil
	}
	if node.Kind != yaml.SequenceNode {
		return nil, errors.New("must be a list of command arguments")
	}
	args := make([]string, 0, len(node.Content))
	for _, argument := range node.Content {
		if argument.Kind != yaml.ScalarNode || argument.Tag != "!!str" {
			return nil, errors.New("each argument must be a string")
		}
		if strings.TrimSpace(argument.Value) == "" || strings.ContainsRune(argument.Value, '\x00') {
			return nil, errors.New("arguments must be non-empty and cannot contain NUL")
		}
		args = append(args, argument.Value)
	}
	return args, nil
}

// Program returns the configured executable path.
func (entry BinaryEntry) Program() string { return entry.stringValue(binaryProgramKey) }

// Download returns the optional package URL.
func (entry BinaryEntry) Download() string { return entry.stringValue(binaryDownloadKey) }

// Checksum returns the optional checksum value or checksum source URL.
func (entry BinaryEntry) Checksum() string { return entry.stringValue(binaryChecksumKey) }

// ZipType returns the optional archive extraction type.
func (entry BinaryEntry) ZipType() string { return entry.stringValue(binaryZipTypeKey) }

// VersionArgs returns a copy of the configured argv tokens.
func (entry BinaryEntry) VersionArgs() []string {
	args, _ := stringSlice(entry[binaryVersionArgsKey])
	return args
}

// VersionRegex returns the optional expression used to extract version output.
func (entry BinaryEntry) VersionRegex() string { return entry.stringValue(binaryVersionRegexKey) }

func (entry BinaryEntry) stringValue(key string) string {
	value, _ := entry[key].(string)
	return strings.TrimSpace(value)
}

// ForEntry returns the normalized binary metadata for an OS/architecture pair.
func (paths BinaryPaths) ForEntry(goos, goarch string) (BinaryEntry, string, error) {
	key := platformKey(goos, goarch)
	value, exists := paths[key]
	if !exists {
		return nil, key, nil
	}
	entry, err := binaryEntry(value)
	if err != nil {
		return nil, key, &EngineFieldError{Field: "binary_path." + key, Err: err}
	}
	return entry.Normalize(), key, nil
}

// CurrentEntry returns the current platform's structured binary metadata.
func (paths BinaryPaths) CurrentEntry() (BinaryEntry, string, error) {
	return paths.ForEntry(runtime.GOOS, runtime.GOARCH)
}

// Current returns the configured executable path for the current OS and architecture.
func (paths BinaryPaths) Current() (path, key string) {
	return paths.For(runtime.GOOS, runtime.GOARCH)
}

// For returns the configured path and normalized key for an OS/architecture pair.
func (paths BinaryPaths) For(goos, goarch string) (path, key string) {
	entry, key, err := paths.ForEntry(goos, goarch)
	if err != nil || entry == nil {
		return "", key
	}
	return entry.Program(), key
}

// Normalize trims configured executable paths without restricting platform keys.
func (paths BinaryPaths) Normalize() BinaryPaths {
	if paths == nil {
		return nil
	}
	normalized := make(BinaryPaths, len(paths))
	for key, value := range paths {
		switch entry := value.(type) {
		case string:
			normalized[key] = strings.TrimSpace(entry)
		case BinaryEntry:
			normalized[key] = entry.Normalize()
		case map[string]any:
			normalized[key] = BinaryEntry(entry).Normalize()
		default:
			normalized[key] = value
		}
	}
	return normalized
}

func (entry BinaryEntry) Normalize() BinaryEntry {
	normalized := make(BinaryEntry, len(entry))
	for key, value := range entry {
		switch key {
		case binaryProgramKey, binaryDownloadKey, binaryChecksumKey, binaryZipTypeKey, binaryVersionRegexKey:
			if text, ok := value.(string); ok {
				normalized[key] = strings.TrimSpace(text)
			} else {
				normalized[key] = value
			}
		case binaryVersionArgsKey:
			if args, ok := stringSlice(value); ok {
				for index := range args {
					args[index] = strings.TrimSpace(args[index])
				}
				normalized[key] = args
			} else {
				normalized[key] = value
			}
		default:
			normalized[key] = value
		}
	}
	return normalized
}

// Validate checks that each platform key uses lowercase alphanumeric components.
func (paths BinaryPaths) Validate() error {
	keys := make([]string, 0, len(paths))
	for key := range paths {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	var validationErrors []error
	for _, key := range keys {
		if !validPlatformKey(key) {
			validationErrors = append(validationErrors, &EngineFieldError{
				Field: "binary_path." + key,
				Err:   fmt.Errorf("must use lowercase GOOS_GOARCH identifiers"),
			})
		}
		entry, err := binaryEntry(paths[key])
		if err != nil {
			validationErrors = append(validationErrors, &EngineFieldError{Field: "binary_path." + key, Err: err})
			continue
		}
		validationErrors = append(validationErrors, entry.validate("binary_path."+key)...)
	}
	return errors.Join(validationErrors...)
}

func (entry BinaryEntry) validate(field string) []error {
	var validationErrors []error
	for key := range entry {
		switch key {
		case binaryProgramKey, binaryDownloadKey, binaryChecksumKey, binaryZipTypeKey, binaryVersionArgsKey, binaryVersionRegexKey:
		default:
			validationErrors = append(validationErrors, &EngineFieldError{Field: field + "." + key, Err: fmt.Errorf("unknown field %q", key)})
		}
	}
	program, ok := entry[binaryProgramKey].(string)
	if !ok || strings.TrimSpace(program) == "" {
		validationErrors = append(validationErrors, &EngineFieldError{Field: field + "." + binaryProgramKey, Err: errors.New("must not be empty and must be a string")})
	}
	for _, key := range []string{binaryDownloadKey, binaryChecksumKey, binaryZipTypeKey, binaryVersionRegexKey} {
		value, exists := entry[key]
		if !exists {
			continue
		}
		text, ok := value.(string)
		if !ok {
			validationErrors = append(validationErrors, &EngineFieldError{Field: field + "." + key, Err: errors.New("must be a string")})
			continue
		}
		text = strings.TrimSpace(text)
		if key == binaryChecksumKey && strings.ContainsRune(text, '\x00') {
			validationErrors = append(validationErrors, &EngineFieldError{Field: field + "." + key, Err: errors.New("cannot contain NUL")})
		}
		if key == binaryDownloadKey && text != "" {
			if err := validateDownloadURL(text); err != nil {
				validationErrors = append(validationErrors, &EngineFieldError{Field: field + "." + key, Err: err})
			}
		}
		if key == binaryVersionRegexKey && text != "" {
			if _, err := regexp.Compile(text); err != nil {
				validationErrors = append(validationErrors, &EngineFieldError{Field: field + "." + key, Err: fmt.Errorf("is not a valid regular expression: %w", err)})
			}
		}
	}
	if value, exists := entry[binaryVersionArgsKey]; exists && value != nil {
		args, ok := stringSlice(value)
		if !ok {
			validationErrors = append(validationErrors, &EngineFieldError{Field: field + "." + binaryVersionArgsKey, Err: errors.New("must be a list of strings")})
		} else {
			for index, argument := range args {
				if strings.TrimSpace(argument) == "" || strings.ContainsRune(argument, '\x00') {
					validationErrors = append(validationErrors, &EngineFieldError{Field: fmt.Sprintf("%s.%s[%d]", field, binaryVersionArgsKey, index), Err: errors.New("must be non-empty and cannot contain NUL")})
				}
			}
		}
	}
	return validationErrors
}

func binaryEntry(value any) (BinaryEntry, error) {
	switch entry := value.(type) {
	case string:
		return BinaryEntry{binaryProgramKey: entry}, nil
	case BinaryEntry:
		return entry, nil
	case map[string]any:
		return BinaryEntry(entry), nil
	default:
		return nil, fmt.Errorf("must be a path string or binary entry object, got %T", value)
	}
}

func stringSlice(value any) ([]string, bool) {
	switch args := value.(type) {
	case []string:
		return append([]string(nil), args...), true
	case []any:
		result := make([]string, len(args))
		for index, argument := range args {
			text, ok := argument.(string)
			if !ok {
				return nil, false
			}
			result[index] = text
		}
		return result, true
	default:
		return nil, false
	}
}

func validateDownloadURL(value string) error {
	if len(value) > maximumDownloadURLBytes || strings.ContainsAny(value, " \r\n\t") {
		return errors.New("must be an absolute HTTP or HTTPS URL")
	}
	parsed, err := url.Parse(value)
	if err != nil || (parsed.Scheme != "http" && parsed.Scheme != "https") || parsed.Host == "" || parsed.User != nil {
		return errors.New("must be an absolute HTTP or HTTPS URL without embedded credentials")
	}
	return nil
}

func platformKey(goos, goarch string) string {
	return strings.ToLower(strings.TrimSpace(goos)) + "_" + strings.ToLower(strings.TrimSpace(goarch))
}

func validPlatformKey(key string) bool {
	if !strings.Contains(key, "_") {
		return false
	}
	for _, part := range strings.Split(key, "_") {
		if !validPlatformIdentifier(part) {
			return false
		}
	}
	return true
}

func validPlatformIdentifier(value string) bool {
	if value == "" {
		return false
	}
	for _, char := range value {
		if (char < 'a' || char > 'z') && (char < '0' || char > '9') {
			return false
		}
	}
	return true
}

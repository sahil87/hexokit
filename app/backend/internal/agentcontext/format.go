package agentcontext

import (
	"bufio"
	"bytes"
	"fmt"
	"io"
	"time"

	"gopkg.in/yaml.v3"
)

const (
	schemaVersion = 1
	delimiter     = "---\n"
	maxHeaderSize = 64 * 1024
	maxNoteSize   = maxHeaderSize + BodyLimit + 1
)

type Facts struct {
	Agent        string `yaml:"agent,omitempty" json:"agent"`
	AgentSession string `yaml:"agent_session,omitempty" json:"agent_session"`
	Transcript   string `yaml:"transcript,omitempty" json:"transcript"`
	TabURL       string `yaml:"tab_url,omitempty" json:"tab_url"`
	CWD          string `yaml:"cwd,omitempty" json:"cwd"`
	Repo         string `yaml:"repo,omitempty" json:"repo"`
	Branch       string `yaml:"branch,omitempty" json:"branch"`
	Head         string `yaml:"head,omitempty" json:"head"`
}

type Header struct {
	SchemaVersion int    `yaml:"schema_version" json:"-"`
	ID            string `yaml:"id" json:"id"`
	Name          string `yaml:"name,omitempty" json:"name"`
	SavedAt       string `yaml:"saved_at" json:"saved_at"`
	Facts         `yaml:",inline"`
}

func encode(header Header, body []byte) ([]byte, error) {
	yamlHeader, err := yaml.Marshal(header)
	if err != nil {
		return nil, fmt.Errorf("encode context header: %w", err)
	}
	if len(yamlHeader)+2*len(delimiter) > maxHeaderSize {
		return nil, fmt.Errorf("context header exceeds %d bytes", maxHeaderSize)
	}
	var out bytes.Buffer
	out.WriteString(delimiter)
	out.Write(yamlHeader)
	out.WriteString(delimiter)
	out.Write(body)
	if body[len(body)-1] != '\n' {
		out.WriteByte('\n')
	}
	return out.Bytes(), nil
}

// parseHeader reads only the first fenced block. The byte count includes the
// fences and locates the body even when it begins with a delimiter of its own.
func parseHeader(r io.Reader, id string) (Header, int, error) {
	lines := bufio.NewReader(io.LimitReader(r, maxHeaderSize))
	line, err := lines.ReadBytes('\n')
	if err != nil || string(line) != delimiter {
		return Header{}, 0, fmt.Errorf("missing context header")
	}
	var yamlHeader bytes.Buffer
	for {
		line, err = lines.ReadBytes('\n')
		if err != nil {
			return Header{}, 0, fmt.Errorf("unterminated or oversized context header")
		}
		if string(line) == delimiter {
			break
		}
		yamlHeader.Write(line)
	}
	var header Header
	if err := yaml.Unmarshal(yamlHeader.Bytes(), &header); err != nil {
		return Header{}, 0, fmt.Errorf("invalid context header: %w", err)
	}
	savedAt, err := time.Parse(time.RFC3339, header.SavedAt)
	if header.SchemaVersion != schemaVersion || header.ID != id ||
		err != nil || savedAt.UTC().Format(time.RFC3339) != header.SavedAt {
		return Header{}, 0, fmt.Errorf("invalid context schema version, id or save time")
	}
	if header.Name != "" {
		if err := ValidateName(header.Name); err != nil {
			return Header{}, 0, err
		}
	}
	return header, 2*len(delimiter) + yamlHeader.Len(), nil
}

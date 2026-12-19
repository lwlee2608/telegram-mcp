package tools

import (
	"errors"
	"fmt"
	"strings"
	"unicode/utf16"

	"github.com/lwlee2608/telegram-mcp/internal/telegram"
)

func messageText(text string, codeBlocks bool) (string, []telegram.MessageEntity, error) {
	if !codeBlocks {
		return text, nil, nil
	}
	var out strings.Builder
	var entities []telegram.MessageEntity
	// Telegram counts UTF-16 code units, not bytes or runes.
	offset, start := 0, -1
	lineNumber := 0
	for line := range strings.SplitSeq(strings.ReplaceAll(text, "\r\n", "\n"), "\n") {
		lineNumber++
		if line != "```" && strings.HasPrefix(strings.TrimSpace(line), "```") {
			return "", nil, fmt.Errorf("invalid code fence on line %d: use exactly three backticks without spaces or a language tag", lineNumber)
		}
		if line == "```" {
			if start < 0 {
				start = offset
				continue
			}
			length := offset - start - 1 // exclude the newline before the closing fence
			if length <= 0 {
				return "", nil, errors.New("empty code block")
			}
			entities = append(entities, telegram.MessageEntity{Type: "pre", Offset: start, Length: length})
			start = -1
			continue
		}
		out.WriteString(line)
		out.WriteByte('\n')
		offset++
		for _, r := range line {
			offset += utf16.RuneLen(r)
		}
	}
	if start >= 0 {
		return "", nil, errors.New("unclosed code block: use three backticks on a line by themselves at each end")
	}
	return strings.TrimSuffix(out.String(), "\n"), entities, nil
}

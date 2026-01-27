package resolver

import (
	"bufio"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"gopkg.in/yaml.v3"
)

type Frontmatter struct {
	Extends  string   `yaml:"extends"`
	Includes []string `yaml:"includes"`
}

const frontmatterSeparator = "---"
const inlineIncludePattern = `<!--\s*include:\s*(.*?)\s*-->`

var inlineIncludeRegex = regexp.MustCompile(inlineIncludePattern)

func ParseFrontmatter(reader io.Reader) (*Frontmatter, string, error) {
	scanner := bufio.NewScanner(reader)
	var lines []string
	var inFrontmatter bool
	var frontmatterLines []string
	var contentLines []string

	for scanner.Scan() {
		line := scanner.Text()
		lines = append(lines, line)

		if len(lines) == 1 && strings.TrimSpace(line) == frontmatterSeparator {
			inFrontmatter = true
			continue
		}

		if inFrontmatter {
			if strings.TrimSpace(line) == frontmatterSeparator {
				inFrontmatter = false
				continue
			}
			frontmatterLines = append(frontmatterLines, line)
		} else {
			if len(lines) > 1 || strings.TrimSpace(line) != frontmatterSeparator {
				contentLines = append(contentLines, line)
			}
		}
	}

	if err := scanner.Err(); err != nil {
		return nil, "", fmt.Errorf("error reading file: %w", err)
	}

	var frontmatter Frontmatter
	if len(frontmatterLines) > 0 {
		frontmatterContent := strings.Join(frontmatterLines, "\n")
		if err := yaml.Unmarshal([]byte(frontmatterContent), &frontmatter); err != nil {
			return nil, "", fmt.Errorf("error parsing frontmatter: %w", err)
		}
	}

	content := strings.Join(contentLines, "\n")
	return &frontmatter, content, nil
}

func Resolve(filePath string, visited map[string]bool) (resolved string, err error) {
	if visited == nil {
		visited = make(map[string]bool)
	}

	absPath, err := filepath.Abs(filePath)
	if err != nil {
		return "", fmt.Errorf("error resolving absolute path for %s: %w", filePath, err)
	}

	if visited[absPath] {
		return "", fmt.Errorf("circular dependency detected: %s", absPath)
	}

	visited[absPath] = true
	defer func() { delete(visited, absPath) }()

	file, err := os.Open(absPath)
	if err != nil {
		return "", fmt.Errorf("error opening file %s: %w", absPath, err)
	}
	defer func() {
		if closeErr := file.Close(); closeErr != nil && err == nil {
			err = fmt.Errorf("error closing file %s: %w", absPath, closeErr)
		}
	}()

	frontmatter, content, err := ParseFrontmatter(file)
	if err != nil {
		return "", fmt.Errorf("error parsing file %s: %w", absPath, err)
	}

	var result strings.Builder

	if frontmatter.Extends != "" {
		extendsPath := resolvePath(frontmatter.Extends, filepath.Dir(absPath))
		extendsContent, err := Resolve(extendsPath, visited)
		if err != nil {
			return "", fmt.Errorf("error resolving extends file %s: %w", extendsPath, err)
		}
		if extendsContent != "" {
			result.WriteString(extendsContent)
			result.WriteString("\n\n")
		}
	}

	for _, includePath := range frontmatter.Includes {
		includeFullPath := resolvePath(includePath, filepath.Dir(absPath))
		includeContent, err := Resolve(includeFullPath, visited)
		if err != nil {
			return "", fmt.Errorf("error resolving include file %s: %w", includeFullPath, err)
		}
		if includeContent != "" {
			result.WriteString(includeContent)
			result.WriteString("\n\n")
		}
	}

	if content != "" {
		resolvedContent, err := resolveInlineIncludes(content, absPath, visited)
		if err != nil {
			return "", err
		}
		result.WriteString(resolvedContent)
	}

	return strings.TrimSpace(result.String()), nil
}

func resolvePath(path, basePath string) string {
	if filepath.IsAbs(path) {
		return path
	}
	return filepath.Join(basePath, path)
}

func ValidateChain(filePath string) error {
	_, err := Resolve(filePath, nil)
	return err
}

func GetDependencyChain(filePath string, visited map[string]bool) (chain []string, err error) {
	if visited == nil {
		visited = make(map[string]bool)
	}

	absPath, err := filepath.Abs(filePath)
	if err != nil {
		return nil, fmt.Errorf("error resolving absolute path for %s: %w", filePath, err)
	}

	if visited[absPath] {
		return nil, fmt.Errorf("circular dependency detected: %s", absPath)
	}

	visited[absPath] = true
	defer func() { delete(visited, absPath) }()

	chain = append(chain, absPath)

	file, err := os.Open(absPath)
	if err != nil {
		return nil, fmt.Errorf("error opening file %s: %w", absPath, err)
	}
	defer func() {
		if closeErr := file.Close(); closeErr != nil && err == nil {
			err = fmt.Errorf("error closing file %s: %w", absPath, closeErr)
		}
	}()

	frontmatter, content, err := ParseFrontmatter(file)
	if err != nil {
		return nil, fmt.Errorf("error parsing file %s: %w", absPath, err)
	}

	if frontmatter.Extends != "" {
		extendsPath := resolvePath(frontmatter.Extends, filepath.Dir(absPath))
		extendsChain, err := GetDependencyChain(extendsPath, visited)
		if err != nil {
			return nil, err
		}
		chain = append(extendsChain, chain...)
	}

	for _, includePath := range frontmatter.Includes {
		includeFullPath := resolvePath(includePath, filepath.Dir(absPath))
		includeChain, err := GetDependencyChain(includeFullPath, visited)
		if err != nil {
			return nil, err
		}
		chain = append(chain, includeChain...)
	}

	inlineIncludePaths, err := extractInlineIncludePaths(content, absPath)
	if err != nil {
		return nil, err
	}
	for _, includePath := range inlineIncludePaths {
		includeFullPath := resolvePath(includePath, filepath.Dir(absPath))
		includeChain, err := GetDependencyChain(includeFullPath, visited)
		if err != nil {
			return nil, err
		}
		chain = append(chain, includeChain...)
	}

	return chain, nil
}
func resolveInlineIncludes(content, currentFile string, visited map[string]bool) (string, error) {
	lines := strings.Split(content, "\n")
	inFence := false

	var result strings.Builder
	for i, line := range lines {
		if isFenceLine(line) {
			inFence = !inFence
		}

		resolvedLine := line
		if !inFence {
			var err error
			resolvedLine, err = replaceInlineIncludesInLine(line, currentFile, visited)
			if err != nil {
				return "", err
			}
		}

		result.WriteString(resolvedLine)
		if i < len(lines)-1 {
			result.WriteString("\n")
		}
	}

	return result.String(), nil
}

func extractInlineIncludePaths(content, currentFile string) ([]string, error) {
	lines := strings.Split(content, "\n")
	inFence := false
	var paths []string

	for _, line := range lines {
		if isFenceLine(line) {
			inFence = !inFence
		}
		if inFence {
			continue
		}

		matches := inlineIncludeRegex.FindAllStringSubmatch(line, -1)
		for _, match := range matches {
			includePath := strings.TrimSpace(match[1])
			if includePath == "" {
				return nil, fmt.Errorf("inline include path is empty in %s", currentFile)
			}
			paths = append(paths, includePath)
		}
	}

	return paths, nil
}

func replaceInlineIncludesInLine(line, currentFile string, visited map[string]bool) (string, error) {
	matches := inlineIncludeRegex.FindAllStringSubmatchIndex(line, -1)
	if len(matches) == 0 {
		return line, nil
	}

	var result strings.Builder
	pos := 0
	for _, match := range matches {
		result.WriteString(line[pos:match[0]])
		includePath := strings.TrimSpace(line[match[2]:match[3]])
		if includePath == "" {
			return "", fmt.Errorf("inline include path is empty in %s", currentFile)
		}
		includeFullPath := resolvePath(includePath, filepath.Dir(currentFile))
		includeContent, err := Resolve(includeFullPath, visited)
		if err != nil {
			return "", fmt.Errorf("error resolving inline include file %s: %w", includeFullPath, err)
		}
		result.WriteString(includeContent)
		pos = match[1]
	}
	result.WriteString(line[pos:])

	return result.String(), nil
}

func isFenceLine(line string) bool {
	trimmed := strings.TrimSpace(line)
	return strings.HasPrefix(trimmed, "```") || strings.HasPrefix(trimmed, "~~~")
}

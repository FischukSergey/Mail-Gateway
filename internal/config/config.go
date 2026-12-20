package config

import (
	"os"
	"path/filepath"
	"strings"

	"mail-gateway/internal/domain"
)

const (
	envLogin    = "MAIL_LOGIN"
	envPassword = "MAIL_APP_PASSWORD"
	envHost     = "MAIL_IMAP_HOST"
)

// Config — проверенный вход CLI для одного запуска. Пароль хранится только в памяти.
type Config struct {
	Mode        string
	Profile     domain.Profile
	Password    string
	StatePath   string
	ProjectRoot string
}

// LookupEnv читает переменную окружения процесса.
type LookupEnv func(string) string

// Load проверяет флаги и окружение. Секреты в ошибки не копируются.
func Load(mode, profile, statePath, projectRoot string, lookup LookupEnv) (Config, error) {
	if lookup == nil {
		lookup = os.Getenv
	}

	parsedMode, err := domain.ParseMode(mode)
	if err != nil {
		return Config{}, err
	}
	parsedProfile, err := domain.ParseProfile(profile)
	if err != nil {
		return Config{}, err
	}
	host, err := domain.ResolveHost(parsedProfile, lookup(envHost))
	if err != nil {
		return Config{}, err
	}

	login := strings.TrimSpace(lookup(envLogin))
	password := lookup(envPassword)
	if login == "" || password == "" {
		return Config{}, domain.E(domain.CodeSettings, errMissingSecrets)
	}

	cfg := Config{
		Mode: parsedMode,
		Profile: domain.Profile{
			Name:    parsedProfile,
			Host:    host,
			Port:    domain.IMAPPort,
			Login:   login,
			Account: domain.AccountKey(parsedProfile, login),
		},
		Password:    password,
		ProjectRoot: projectRoot,
	}

	if parsedMode == domain.ModeDelta {
		resolved, err := ValidateStatePath(statePath, projectRoot)
		if err != nil {
			return Config{}, err
		}
		cfg.StatePath = resolved
	} else if strings.TrimSpace(statePath) != "" {
		return Config{}, domain.E(domain.CodeSettings, errUnexpectedState)
	}

	return cfg, nil
}

// ValidateStatePath требует абсолютный путь состояния вне проекта.
func ValidateStatePath(statePath, projectRoot string) (string, error) {
	statePath = strings.TrimSpace(statePath)
	if statePath == "" {
		return "", domain.E(domain.CodeSettings, errMissingState)
	}
	if !filepath.IsAbs(statePath) {
		return "", domain.E(domain.CodeSettings, errRelativeState)
	}

	resolved, err := resolveExistingOrParent(statePath)
	if err != nil {
		return "", domain.E(domain.CodeSettings, err)
	}
	root, err := resolveExistingOrParent(projectRoot)
	if err != nil {
		return "", domain.E(domain.CodeSettings, err)
	}
	inside, err := isInside(resolved, root)
	if err != nil {
		return "", domain.E(domain.CodeSettings, err)
	}
	if inside {
		return "", domain.E(domain.CodeSettings, errStateInsideProject)
	}
	return resolved, nil
}

// FindProjectRoot поднимается по каталогам, пока не найдёт go.mod.
func FindProjectRoot(start string) (string, error) {
	dir, err := filepath.Abs(start)
	if err != nil {
		return "", domain.E(domain.CodeSettings, err)
	}
	for {
		if _, err := os.Stat(filepath.Join(dir, "go.mod")); err == nil {
			return dir, nil
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			return "", domain.E(domain.CodeSettings, errProjectRoot)
		}
		dir = parent
	}
}

func resolveExistingOrParent(path string) (string, error) {
	cleaned := filepath.Clean(path)
	if _, err := os.Lstat(cleaned); err == nil {
		return filepath.EvalSymlinks(cleaned)
	}
	parent := filepath.Dir(cleaned)
	resolvedParent, err := filepath.EvalSymlinks(parent)
	if err != nil {
		return "", err
	}
	return filepath.Join(resolvedParent, filepath.Base(cleaned)), nil
}

func isInside(path, root string) (bool, error) {
	rel, err := filepath.Rel(root, path)
	if err != nil {
		return false, err
	}
	if rel == "." {
		return true, nil
	}
	if rel == ".." || strings.HasPrefix(rel, ".."+string(os.PathSeparator)) {
		return false, nil
	}
	return true, nil
}

type constError string

func (e constError) Error() string { return string(e) }

const (
	errMissingSecrets     constError = "missing mail credentials"
	errMissingState       constError = "missing state path"
	errRelativeState      constError = "state path must be absolute"
	errStateInsideProject constError = "state path must be outside the project"
	errUnexpectedState    constError = "state path is allowed only in delta mode"
	errProjectRoot        constError = "project root with go.mod not found"
)

package main

import (
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
)

func installBinaryName() string {
	if runtime.GOOS == "windows" {
		return appCommand + ".exe"
	}
	return appCommand
}

func installTargetDirs() []string {
	var dirs []string
	if d := strings.TrimSpace(os.Getenv("LEADFORGE_INSTALL_DIR")); d != "" {
		dirs = append(dirs, d)
	}
	if runtime.GOOS == "windows" {
		if la := os.Getenv("LOCALAPPDATA"); la != "" {
			dirs = append(dirs, filepath.Join(la, "Programs", appName))
		}
		if home, err := os.UserHomeDir(); err == nil {
			dirs = append(dirs, filepath.Join(home, "bin"))
		}
		return dirs
	}
	dirs = append(dirs, "/usr/local/bin")
	if home, err := os.UserHomeDir(); err == nil {
		dirs = append(dirs, filepath.Join(home, ".local", "bin"), filepath.Join(home, "bin"))
	}
	return dirs
}

func pathContainsDir(pathEnv, dir string) bool {
	if strings.TrimSpace(dir) == "" {
		return false
	}
	cleanDir := filepath.Clean(dir)
	for _, entry := range filepath.SplitList(pathEnv) {
		entry = strings.TrimSpace(entry)
		if entry == "" {
			continue
		}
		cleanEntry := filepath.Clean(entry)
		if runtime.GOOS == "windows" {
			if strings.EqualFold(cleanEntry, cleanDir) {
				return true
			}
			continue
		}
		if cleanEntry == cleanDir {
			return true
		}
	}
	return false
}

func sameExecutablePath(a, b string) bool {
	fa, errA := os.Stat(a)
	fb, errB := os.Stat(b)
	if errA != nil || errB != nil {
		return false
	}
	return os.SameFile(fa, fb)
}

func copyExecutable(src, dst string) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	tmp := dst + ".tmp"
	out, err := os.OpenFile(tmp, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o755)
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, in); err != nil {
		out.Close()
		os.Remove(tmp)
		return err
	}
	if err := out.Sync(); err != nil {
		out.Close()
		os.Remove(tmp)
		return err
	}
	if err := out.Close(); err != nil {
		os.Remove(tmp)
		return err
	}
	_ = os.Chmod(tmp, 0o755)
	if err := os.Rename(tmp, dst); err != nil {
		if removeErr := os.Remove(dst); removeErr == nil {
			if retryErr := os.Rename(tmp, dst); retryErr == nil {
				return nil
			}
		}
		os.Remove(tmp)
		return err
	}
	return nil
}

func appendLineToRC(rcPath, line string) (bool, error) {
	data, err := os.ReadFile(rcPath)
	if err == nil && strings.Contains(string(data), line) {
		return false, nil
	}
	if err != nil && !os.IsNotExist(err) {
		return false, err
	}
	f, err := os.OpenFile(rcPath, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o644)
	if err != nil {
		return false, err
	}
	defer f.Close()
	prefix := "\n# Added by LeadForge installer\n"
	if len(data) > 0 && !strings.HasSuffix(string(data), "\n") {
		prefix = "\n" + prefix
	}
	if _, err := f.WriteString(prefix + line + "\n"); err != nil {
		return false, err
	}
	return true, nil
}

func appendShellPathLine(rcPath, dir string) (bool, error) {
	line := fmt.Sprintf("export PATH=\"$PATH:%s\"", strings.ReplaceAll(dir, `"`, `\"`))
	return appendLineToRC(rcPath, line)
}

func appendFishPathLine(rcPath, dir string) (bool, error) {
	line := fmt.Sprintf("fish_add_path \"%s\"", strings.ReplaceAll(dir, `"`, `\"`))
	return appendLineToRC(rcPath, line)
}

func ensureDirInWindowsUserPath(dir string) (bool, error) {
	if pathContainsDir(os.Getenv("PATH"), dir) {
		return false, nil
	}
	escaped := strings.ReplaceAll(dir, "'", "''")
	script := fmt.Sprintf(`$dir='%s'; $cur=[Environment]::GetEnvironmentVariable('Path','User'); if ($null -eq $cur) { $cur='' }; $parts=@($cur -split ';' | Where-Object { $_ -ne '' }); $found=@($parts | Where-Object { $_.TrimEnd('\') -ieq $dir.TrimEnd('\') }); if ($found.Count -eq 0) { $new=(@($parts)+$dir) -join ';'; [Environment]::SetEnvironmentVariable('Path',$new,'User'); Write-Output 'changed' } else { Write-Output 'present' }`, escaped)
	out, err := exec.Command("powershell", "-NoProfile", "-NonInteractive", "-Command", script).CombinedOutput()
	if err != nil {
		return false, fmt.Errorf("could not update Windows PATH: %v (%s)", err, strings.TrimSpace(string(out)))
	}
	return strings.Contains(string(out), "changed"), nil
}

func ensureDirInPath(dir string) (bool, error) {
	if runtime.GOOS == "windows" {
		return ensureDirInWindowsUserPath(dir)
	}
	if pathContainsDir(os.Getenv("PATH"), dir) {
		return false, nil
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return false, err
	}
	updated := false
	existing := 0
	for _, name := range []string{".profile", ".bashrc", ".zshrc"} {
		rc := filepath.Join(home, name)
		if fi, err := os.Stat(rc); err == nil && !fi.IsDir() {
			existing++
			changed, err := appendShellPathLine(rc, dir)
			if err != nil {
				return updated, err
			}
			if changed {
				updated = true
			}
		}
	}
	fishRC := filepath.Join(home, ".config", "fish", "config.fish")
	if fi, err := os.Stat(fishRC); err == nil && !fi.IsDir() {
		existing++
		changed, err := appendFishPathLine(fishRC, dir)
		if err != nil {
			return updated, err
		}
		if changed {
			updated = true
		}
	}
	if existing == 0 {
		changed, err := appendShellPathLine(filepath.Join(home, ".profile"), dir)
		if err != nil {
			return updated, err
		}
		updated = changed
	}
	return updated, nil
}

func selfInstallHelp() string {
	return bold(appName+" install") + ` — install this binary into a folder on your PATH

USAGE
  leadforge install [--dir <folder>] [--no-modify-path]

OPTIONS
  --dir <folder>      Install into this folder instead of the default
                      (/usr/local/bin, then ~/.local/bin, then ~/bin).
  --no-modify-path    Don't add the install folder to your shell PATH.
  -h, --help          Show this help.

After installing, the "leadforge" command works from any directory.`
}

func runSelfInstall(args []string) error {
	dir := ""
	modifyPath := true
	for i := 0; i < len(args); i++ {
		arg := args[i]
		switch {
		case arg == "--dir" && i+1 < len(args):
			i++
			dir = args[i]
		case strings.HasPrefix(arg, "--dir="):
			dir = strings.TrimPrefix(arg, "--dir=")
		case arg == "--no-modify-path":
			modifyPath = false
		case arg == "-h" || arg == "--help":
			fmt.Println(selfInstallHelp())
			return nil
		default:
			if strings.HasPrefix(arg, "-") {
				return fmt.Errorf("unknown install option: %s (try: %s install --help)", arg, appCommand)
			}
		}
	}

	exe, err := os.Executable()
	if err != nil {
		return fmt.Errorf("cannot locate current executable: %w", err)
	}
	if resolved, err := filepath.EvalSymlinks(exe); err == nil {
		exe = resolved
	}

	if strings.TrimSpace(dir) == "" {
		for _, candidate := range installTargetDirs() {
			if sameExecutablePath(exe, filepath.Join(candidate, installBinaryName())) || dirWritable(candidate) {
				dir = candidate
				break
			}
		}
	}
	if strings.TrimSpace(dir) == "" {
		return fmt.Errorf("no writable install folder found; pass --dir <folder>")
	}
	absDir, err := filepath.Abs(dir)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(absDir, 0o755); err != nil {
		return fmt.Errorf("cannot create install folder %s: %w", absDir, err)
	}
	target := filepath.Join(absDir, installBinaryName())
	alreadyThere := sameExecutablePath(exe, target)
	if !alreadyThere {
		if err := copyExecutable(exe, target); err != nil {
			return fmt.Errorf("cannot install to %s: %w", target, err)
		}
	}

	pathUpdated := false
	if modifyPath {
		updated, pathErr := ensureDirInPath(absDir)
		if pathErr != nil {
			fmt.Printf("%s %s\n", yellow("Note:"), pathErr.Error())
		} else {
			pathUpdated = updated
		}
	}

	fmt.Printf("%s %s v%s → %s\n", green("Installed"), bold(appName), version, target)
	if alreadyThere {
		fmt.Println(dim("  Already the running executable; nothing to copy."))
	}
	inPath := pathContainsDir(os.Getenv("PATH"), absDir)
	switch {
	case inPath || (modifyPath && pathUpdated && runtime.GOOS == "windows"):
		fmt.Printf("%s Run from any folder: %s\n", dim("Ready:"), bold(appCommand+" --version"))
		if runtime.GOOS == "windows" {
			fmt.Println(dim("  Open a new terminal so Windows reloads your PATH."))
		}
	case modifyPath && pathUpdated:
		fmt.Printf("%s Added %s to your shell PATH.\n", dim("PATH:"), absDir)
		fmt.Printf("%s Restart your terminal (or run \"exec $SHELL -l\"), then: %s\n", dim("Next:"), bold(appCommand+" --version"))
	default:
		fmt.Printf("%s %s is not on PATH. Add it to PATH or pass --dir to a folder already in PATH.\n", yellow("Note:"), absDir)
	}
	return nil
}

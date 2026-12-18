package relfilter

import "testing"

func TestIsJunkDir(t *testing.T) {
	junk := []string{
		".git", ".github", ".vscode", ".idea", ".mvforge-cache",
		".DS_Store", // dir raró con punto
		"node_modules", "NODE_MODULES", "__pycache__", "mvforge-cache",
	}
	for _, n := range junk {
		if !IsJunkDir(n) {
			t.Errorf("IsJunkDir(%q) = false, want true", n)
		}
	}
	keep := []string{
		"js", "data", "img", "audio", "fonts", "icon", "movies",
		"effects", "save", "pictures", "bgm", "Cache", "Saves",
	}
	for _, n := range keep {
		if IsJunkDir(n) {
			t.Errorf("IsJunkDir(%q) = true, want false", n)
		}
	}
}

func TestIsJunkFile(t *testing.T) {
	junk := []string{
		".gitignore", ".gitattributes", ".mvforge-cache", ".DS_Store",
		"README.md", "readme.md", "CHANGELOG.markdown", "LICENSE.md",
		"package.json", "PACKAGE.JSON", "package-lock.json", "yarn.lock",
		"pnpm-lock.yaml", "npm-shrinkwrap.json",
		"Thumbs.db", "THUMBS.DB", "desktop.ini",
		"game.rpgproject", "Game.rmmzproject", "Map001.rvdata2",
		"main.js.bak", "plugins.js.orig", "patch.diff.rej",
		"index.html.tmp", "server.log", "editor.js~",
	}
	for _, n := range junk {
		if !IsJunkFile(n) {
			t.Errorf("IsJunkFile(%q) = false, want true", n)
		}
	}
	keep := []string{
		"index.html", "main.js", "plugins.js", "Map001.json", "rpg_core.js",
		"icon.png", "mplus-1p-regular.ttf", "GameFont.ttf",
		"AnimatedLL_Back.png", "Berserk.ogg", "movie.webm",
		"Claire.json", // jsons de raíz no-manifest: el juego decide
		"LICENSE",     // sin extensión, no markdown
		"NOTICE.txt",  // .txt no se filtra (algunos plugins leen .txt)
	}
	for _, n := range keep {
		if IsJunkFile(n) {
			t.Errorf("IsJunkFile(%q) = true, want false", n)
		}
	}
}

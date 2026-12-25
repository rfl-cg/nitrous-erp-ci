package sefaz

import (
	"embed"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"sync"
)

// Pacote oficial de XSD da NF-e/NFC-e (origem e SHA-256 em schemas/ORIGEM.md), embutido no binário:
// a imagem de produção valida sem volume nem cópia manual. O xmllint lê arquivos, então o pacote é
// extraído uma vez por processo para uma pasta temporária (0600, só do usuário do processo).
//
//go:embed schemas/*.xsd schemas/CadConsultaCadastro/*.xsd schemas/mdfe/*.xsd
var esquemasEmbutidos embed.FS

var (
	esquemasMu  sync.Mutex
	esquemasDir string
)

// diretorioEsquemasEmbutidos devolve a pasta com o pacote extraído, recriando-a se alguém a apagou.
func diretorioEsquemasEmbutidos() (string, error) {
	esquemasMu.Lock()
	defer esquemasMu.Unlock()
	if esquemasDir != "" {
		if info, err := os.Stat(filepath.Join(esquemasDir, "nfe_v4.00.xsd")); err == nil && info.Mode().IsRegular() {
			return esquemasDir, nil
		}
	}
	dir, err := os.MkdirTemp("", "nitrous-nfe-xsd-")
	if err != nil {
		return "", fmt.Errorf("não foi possível preparar os esquemas XSD da NF-e")
	}
	err = fs.WalkDir(esquemasEmbutidos, "schemas", func(path string, f fs.DirEntry, err error) error {
		if err != nil || path == "schemas" {
			return err
		}
		alvo := filepath.Join(dir, filepath.FromSlash(strings.TrimPrefix(path, "schemas/")))
		if f.IsDir() {
			return os.Mkdir(alvo, 0o700)
		}
		b, err := esquemasEmbutidos.ReadFile(path)
		if err != nil {
			return err
		}
		return os.WriteFile(alvo, b, 0o600)
	})
	if err != nil {
		_ = os.RemoveAll(dir)
		return "", fmt.Errorf("não foi possível preparar os esquemas XSD da NF-e")
	}
	esquemasDir = dir
	return dir, nil
}

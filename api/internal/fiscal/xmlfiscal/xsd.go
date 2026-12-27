package xmlfiscal

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
)

// ValidarXSD usa libxml2 em processo separado: o binário Go continua sem cgo.
// Os esquemas são configuração confiável e local, nunca enviados pelo usuário.
// Não devolve stderr do parser: ele pode conter dados fiscais ou credenciais.
func ValidarXSD(ctx context.Context, diretorio, executavel, esquema string, xml []byte) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if diretorio == "" {
		return fmt.Errorf("diretório de esquemas XSD oficiais não configurado; envio bloqueado")
	}
	if bytes.Contains(bytes.ToUpper(xml), []byte("<!DOCTYPE")) || bytes.Contains(bytes.ToUpper(xml), []byte("<!ENTITY")) {
		return fmt.Errorf("DTD e entidades não permitidos no XML fiscal")
	}
	schema, err := filepath.Abs(filepath.Join(diretorio, esquema))
	if err != nil {
		return fmt.Errorf("diretório de esquemas XSD inválido")
	}
	if info, err := os.Stat(schema); err != nil || !info.Mode().IsRegular() {
		return fmt.Errorf("esquema XSD obrigatório ausente: %s", esquema)
	}
	executable := executavel
	if executable == "" {
		executable = "xmllint"
	}
	limite, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	cmd := exec.CommandContext(limite, executable, "--nonet", "--noout", "--schema", schema, "-")
	cmd.Stdin = bytes.NewReader(xml)
	// Desabilita catálogos herdados: dependências devem estar no pacote local.
	for _, env := range os.Environ() {
		if !strings.HasPrefix(env, "XML_CATALOG_FILES=") && !strings.HasPrefix(env, "SGML_CATALOG_FILES=") {
			cmd.Env = append(cmd.Env, env)
		}
	}
	cmd.Env = append(cmd.Env, "XML_CATALOG_FILES=", "SGML_CATALOG_FILES=")
	if err := cmd.Run(); err != nil {
		if limite.Err() != nil {
			return limite.Err()
		}
		return fmt.Errorf("validação XSD falhou (%s): confira XML, pacote completo e instalação do xmllint", esquema)
	}
	return nil
}

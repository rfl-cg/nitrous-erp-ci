package nfse

import (
	"bytes"
	"context"
	"embed"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"

	"nitrous/api/internal/fiscal"
	"nitrous/api/internal/fiscal/xmlfiscal"
)

//go:embed schemas/producao/Schemas/1.01/*.xsd schemas/homologacao/*.xsd schemas/v1.02/*.xsd
var esquemas embed.FS

// ValidarXSD usa o pacote oficial embutido: no 1.01 um por ambiente; no 1.02 o mesmo nos dois (os ZIPs são iguais byte a byte).
// O nome do esquema diz o leiaute (ver Esquema).
// Requer xmllint/libxml2 no runtime; ausência bloqueia a transmissão.
func ValidarXSD(ctx context.Context, ambiente fiscal.Ambiente, esquema string, xml []byte, executavel string) error {
	v102 := false
	switch esquema {
	case "DPS_v1.01.xsd", "pedRegEvento_v1.01.xsd", "NFSe_v1.01.xsd":
	case "DPS_v1.02.xsd", "pedRegEvento_v1.02.xsd", "NFSe_v1.02.xsd":
		v102 = true
	default:
		return fmt.Errorf("esquema NFS-e não suportado")
	}
	pasta := "schemas/producao/Schemas/1.01"
	if ambiente == fiscal.Homologacao {
		pasta = "schemas/homologacao"
	} else if ambiente != fiscal.Producao {
		return fmt.Errorf("ambiente NFS-e inválido")
	}
	if v102 {
		pasta = "schemas/v1.02"
	}
	local, err := os.MkdirTemp("", "nitrous-nfse-xsd-")
	if err != nil {
		return fmt.Errorf("não foi possível preparar esquemas NFS-e")
	}
	defer os.RemoveAll(local)
	files, err := fs.ReadDir(esquemas, pasta)
	if err != nil {
		return err
	}
	for _, f := range files {
		b, err := esquemas.ReadFile(pasta + "/" + f.Name())
		if err != nil {
			return err
		}
		// O pacote oficial de 09/02/2026 usa âncoras de regex .NET em TSSerieDPS.
		// Em XML Schema 1.0/libxml2, ^ e $ são literais, rejeitando toda série
		// numérica válida. Corrige somente esse padrão na cópia temporária.
		// O original versionado permanece intacto; IdDPS também limita a série.
		if ambiente == fiscal.Producao && !v102 && f.Name() == "tiposSimples_v1.01.xsd" {
			b = bytes.Replace(b, []byte(`value="^0{0,4}\d{1,5}$"`), []byte(`value="0{0,4}[0-9]{1,5}"`), 1)
		}
		if err = os.WriteFile(filepath.Join(local, f.Name()), b, 0600); err != nil {
			return fmt.Errorf("não foi possível preparar esquemas NFS-e")
		}
	}
	return xmlfiscal.ValidarXSD(ctx, local, executavel, esquema, xml)
}

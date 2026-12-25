package notas

import (
	"archive/zip"
	"bytes"
	"context"
	"fmt"
	"regexp"

	"nitrous/api/internal/platform/apperr"

	"github.com/google/uuid"
)

const MIMEPDF = "application/pdf"

type ArquivoDanfe struct {
	Nome  string
	Dados []byte
}

var chaveNomePDF = regexp.MustCompile(`^[0-9A-Z]{44}$`)

func arquivoDanfe(d Danfe) (ArquivoDanfe, error) {
	nome := d.Chave
	if !chaveNomePDF.MatchString(nome) {
		nome = fmt.Sprintf("%d-%d-%d", d.Modelo, d.Serie, d.Numero)
	}
	b, err := renderizarDanfePDF(d)
	if err != nil {
		return ArquivoDanfe{}, fmt.Errorf("gerar PDF do DANFE: %w", err)
	}
	return ArquivoDanfe{Nome: nome + "-danfe.pdf", Dados: b}, nil
}

// DanfePDF usa as mesmas permissões por nota e loja da impressão autenticada.
func (s *Service) DanfePDF(ctx context.Context, modelo int, id uuid.UUID) (ArquivoDanfe, error) {
	d, err := s.Danfe(ctx, modelo, id)
	if err != nil {
		return ArquivoDanfe{}, err
	}
	return arquivoDanfe(d)
}

// DanfePDFDoPortal é o PDF para o portal do cliente, que já provou que a nota é dele: os mesmos estados do link público.
func (s *Service) DanfePDFDoPortal(ctx context.Context, id uuid.UUID) (ArquivoDanfe, error) {
	d, err := s.danfeLiberado(ctx, id)
	if err != nil {
		return ArquivoDanfe{}, err
	}
	return arquivoDanfe(d)
}

// DanfePDFPorToken respeita os mesmos estados e o mesmo token da impressão pública.
func (s *Service) DanfePDFPorToken(ctx context.Context, token string) (ArquivoDanfe, error) {
	d, err := s.DanfePorToken(ctx, token)
	if err != nil {
		return ArquivoDanfe{}, err
	}
	return arquivoDanfe(d)
}

// Limites da exportação em ZIP (revisão da X-22): o ZIP é montado em memória, e cada PDF pode trazer o logotipo da loja (até 2 MB).
const (
	maxDanfesZIP      = 50
	maxBytesDanfesZIP = 100 << 20
)

// DanfesZIP exporta os mesmos PDFs que podem ser baixados individualmente.
func (s *Service) DanfesZIP(ctx context.Context, modelo int, ids []uuid.UUID) ([]byte, error) {
	if len(ids) > maxDanfesZIP {
		return nil, apperr.InvalidMsg(fmt.Sprintf("Exporte no máximo %d notas por vez.", maxDanfesZIP))
	}
	var b bytes.Buffer
	pasta := zip.NewWriter(&b)
	vistos := make(map[uuid.UUID]bool, len(ids))
	for _, id := range ids {
		if vistos[id] {
			continue
		}
		vistos[id] = true
		d, err := s.Danfe(ctx, modelo, id)
		if err != nil {
			return nil, err
		}
		switch d.Status {
		case "autorizada", "cancelada", "denegada":
		default:
			return nil, apperr.Conflict("Selecione somente notas já emitidas.")
		}
		arq, err := arquivoDanfe(d)
		if err != nil {
			return nil, err
		}
		w, err := pasta.CreateHeader(&zip.FileHeader{Name: arq.Nome, Method: zip.Deflate})
		if err != nil {
			return nil, err
		}
		if _, err := w.Write(arq.Dados); err != nil {
			return nil, err
		}
		if b.Len() > maxBytesDanfesZIP {
			return nil, apperr.InvalidMsg("O arquivo ficou grande demais: exporte menos notas por vez.")
		}
	}
	if err := pasta.Close(); err != nil {
		return nil, err
	}
	return b.Bytes(), nil
}

package cadastros

import (
	"bytes"
	"context"
	"image"
	_ "image/jpeg"
	_ "image/png"
	"net/http"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/audit"
	"nitrous/api/internal/platform/authctx"
	"nitrous/api/internal/platform/edicao"
	"nitrous/api/internal/platform/perms"
	"nitrous/api/internal/platform/storage"
	"nitrous/api/internal/platform/texto"
)

// maxLogo é o teto do logo da loja (o handler lê até maxLogo+1 com httpapi.LerUpload).
const maxLogo = 2 << 20

// validarLogo recusa SVG e decodifica a imagem para não aceitar apenas um cabeçalho forjado.
func validarLogo(b []byte) (string, error) {
	if len(b) == 0 || len(b) > maxLogo {
		return "", apperr.InvalidMsg("Envie uma imagem de até 2 MB.")
	}
	c, f, err := image.DecodeConfig(bytes.NewReader(b))
	if err != nil || (f != "png" && f != "jpeg") || c.Width > 8192 || c.Height > 8192 || c.Width*c.Height > 16000000 {
		return "", apperr.InvalidMsg("Envie uma imagem PNG ou JPG válida, com até 16 milhões de pixels. SVG não é permitido.")
	}
	if _, _, err = image.Decode(bytes.NewReader(b)); err != nil {
		return "", apperr.InvalidMsg("Imagem inválida.")
	}
	return http.DetectContentType(b), nil
}

func (s *Service) SalvarLogo(ctx context.Context, st storage.Storage, loja uuid.UUID, nome string, b []byte, versao *time.Time) (Anexo, error) {
	if err := perms.Require(ctx, "config.empresa"); err != nil {
		return Anexo{}, err
	}
	mime, err := validarLogo(b)
	if err != nil {
		return Anexo{}, err
	}
	p := authctx.Atual(ctx)
	a := Anexo{ID: uuid.Must(uuid.NewV7()), Nome: texto.NomeEnviado(nome), Mime: mime, Tamanho: int64(len(b)), CriadoEm: time.Now()}
	key := p.TenantID.String() + "/logo/" + loja.String() + "/" + a.ID.String()
	gravado := false
	var antiga *uuid.UUID
	var chaveAntiga string
	err = s.db.Tx(ctx, func(tx pgx.Tx) error {
		if err := confereLojaLogo(ctx, tx, loja); err != nil {
			return err
		}
		var err error
		antiga, chaveAntiga, err = logoBloqueada(ctx, tx, loja)
		if err != nil {
			return err
		}
		if err := edicao.ConferirLinha(ctx, tx, versao, "Loja", `SELECT updated_at FROM lojas WHERE id=$1 FOR NO KEY UPDATE`, loja); err != nil {
			return err
		}
		if err := st.Put(ctx, key, b); err != nil {
			return err
		}
		gravado = true
		if _, err := tx.Exec(ctx, `INSERT INTO anexos(id,tenant_id,entidade,entidade_id,nome,mime,tamanho,storage_key,created_by) VALUES($1,app_tenant(),'loja:logo',$2,$3,$4,$5,$6,$7)`, a.ID, loja, a.Nome, mime, a.Tamanho, key, p.AtorID()); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `UPDATE lojas SET logo_id=$2 WHERE id=$1`, loja, a.ID); err != nil {
			return err
		}
		if err := apagarLogoRegistro(ctx, tx, antiga); err != nil {
			return err
		}
		return audit.Log(ctx, tx, "loja", loja, "logomarca_alterada", nil)
	})
	if err != nil && gravado {
		storage.Remover(ctx, st, key, "cadastros.logo.descartar_novo")
	}
	if err == nil {
		storage.Remover(ctx, st, chaveAntiga, "cadastros.logo.apagar_antigo")
	}
	return a, err
}

// Logo devolve uma imagem embutida: não expõe chaves do armazenamento nem URLs sem autenticação.
func (s *Service) Logo(ctx context.Context, st storage.Storage, loja uuid.UUID) (LogoLojaResposta, error) {
	var out LogoLojaResposta
	err := s.db.LeituraConsistente(ctx, func(tx pgx.Tx) error {
		if err := confereLojaLogo(ctx, tx, loja); err != nil {
			return err
		}
		var err error
		if err = tx.QueryRow(ctx, `SELECT updated_at FROM lojas WHERE id=$1`, loja).Scan(&out.AtualizadoEm); err != nil {
			return err
		}
		out.Imagem, err = LogoNaTransacao(ctx, tx, st, loja)
		return err
	})
	return out, err
}

func (s *Service) RemoverLogo(ctx context.Context, st storage.Storage, loja uuid.UUID) error {
	if err := perms.Require(ctx, "config.empresa"); err != nil {
		return err
	}
	var chaveAntiga string
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		if err := confereLojaLogo(ctx, tx, loja); err != nil {
			return err
		}
		antiga, key, err := logoBloqueada(ctx, tx, loja)
		if err != nil {
			return err
		}
		chaveAntiga = key
		if _, err := tx.Exec(ctx, `UPDATE lojas SET logo_id=NULL WHERE id=$1`, loja); err != nil {
			return err
		}
		if err := apagarLogoRegistro(ctx, tx, antiga); err != nil {
			return err
		}
		return audit.Log(ctx, tx, "loja", loja, "logomarca_removida", nil)
	})
	if err == nil {
		storage.Remover(ctx, st, chaveAntiga, "cadastros.logo.remover")
	}
	return err
}

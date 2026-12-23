package marketing

import (
	"bytes"
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"image"
	_ "image/jpeg"
	_ "image/png"
	"os"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"nitrous/api/internal/cadastros"
	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/authctx"
	"nitrous/api/internal/platform/perms"
	"nitrous/api/internal/platform/storage"
)

func (s *Service) ComArquivos(st storage.Storage) { s.arquivos = st }

func (s *Service) tokenMidia(tenant, id uuid.UUID, tipo string) string {
	return s.assinarLink(linkEmail{Empresa: tenant, Cliente: id, Midia: tipo, Expira: time.Now().AddDate(2, 0, 0).Unix()})
}

func chaveImagem(tenant, id uuid.UUID) string {
	return fmt.Sprintf("%s/marketing/imagens/%s", tenant, id)
}

func (s *Service) gravarImagemCampanha(ctx context.Context, dados []byte) (ImagemCampanhaMarketing, error) {
	if err := perms.Require(ctx, editarPublico); err != nil {
		return ImagemCampanhaMarketing{}, err
	}
	if s.arquivos == nil || s.urlPublica == "" {
		return ImagemCampanhaMarketing{}, apperr.Conflict("O armazenamento de imagens está indisponível.")
	}
	info, formato, err := image.DecodeConfig(bytes.NewReader(dados))
	if len(dados) > tamanhoImagem || err != nil || (formato != "jpeg" && formato != "png") || info.Width > 4096 || info.Height > 4096 {
		return ImagemCampanhaMarketing{}, apperr.InvalidMsg("Escolha uma imagem PNG ou JPEG de até 1 MB e 4096 pixels por lado.")
	}
	p := authctx.Atual(ctx)
	id := uuid.New()
	if err := s.arquivos.Put(ctx, chaveImagem(p.TenantID, id), dados); err != nil {
		return ImagemCampanhaMarketing{}, err
	}
	return ImagemCampanhaMarketing{URL: s.urlPublica + "/v1/publico/marketing/imagem/" + s.tokenMidia(p.TenantID, id, "imagem")}, nil
}

func (s *Service) lerMidiaCampanha(ctx context.Context, token, tipo string) ([]byte, string, error) {
	l, err := s.abrirLink(token, false, false)
	if err != nil || l.Midia != tipo {
		return nil, "", apperr.NotFound("Conteúdo da promoção")
	}
	if tipo == "imagem" {
		if s.arquivos == nil {
			return nil, "", apperr.NotFound("Imagem")
		}
		b, err := s.arquivos.Get(ctx, chaveImagem(l.Empresa, l.Cliente))
		if errors.Is(err, os.ErrNotExist) {
			return nil, "", apperr.NotFound("Imagem")
		}
		return b, "", err // o tipo da imagem é reconhecido pelo handler (net/http fica fora do service)
	}
	ctx = authctx.With(ctx, authctx.Principal{TenantID: l.Empresa, Tipo: "publico", Canal: "link"})
	var b []byte
	contentType := "text/html; charset=utf-8"
	err = s.db.Tx(ctx, func(tx pgx.Tx) error {
		if tipo == "mensagem" {
			var html string
			err := tx.QueryRow(ctx, `SELECT html FROM mk_envios WHERE id=$1 AND html<>''`, l.Cliente).Scan(&html)
			b = []byte(html)
			return err
		}
		img, err := cadastros.LogoNaTransacao(ctx, tx, s.arquivos, l.Cliente)
		if err != nil {
			return err
		}
		tipo, dados, ok := strings.Cut(img, ";base64,")
		if !ok {
			return apperr.NotFound("Logomarca")
		}
		contentType = strings.TrimPrefix(tipo, "data:")
		b, err = base64.StdEncoding.DecodeString(dados)
		return err
	})
	return b, contentType, err
}

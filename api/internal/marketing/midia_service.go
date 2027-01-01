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
	"nitrous/api/internal/platform/br"
	"nitrous/api/internal/platform/linkpublico"
	"nitrous/api/internal/platform/perms"
	"nitrous/api/internal/platform/storage"
)

func (s *Service) ComArquivos(st storage.Storage) { s.arquivos = st }

func (s *Service) tokenMidia(tenant, id uuid.UUID, tipo string, campanha *uuid.UUID, dias int) string {
	agora := time.Now()
	return s.assinarLink(linkEmail{Empresa: tenant, Cliente: id, Midia: tipo, Campanha: campanha, Emitido: agora.UnixMicro(),
		Expira: br.FimDoDia(agora.AddDate(0, 0, dias)).Unix()})
}

const caminhoImagem = "/v1/publico/marketing/imagem/"

// renovarImagem refaz, no envio, o endereço de uma imagem guardada na promoção: a validade conta deste envio e o cancelamento
// da promoção a alcança. O que não é imagem nossa volta como veio.
func (s *Service) renovarImagem(tenant uuid.UUID, endereco string, campanha *uuid.UUID, dias int) string {
	antigo, ok := strings.CutPrefix(endereco, s.urlPublica+caminhoImagem)
	if !ok {
		return endereco
	}
	l, ok := s.lerAssinado(antigo, false)
	if !ok || l.Midia != "imagem" || l.Empresa != tenant {
		return endereco
	}
	return s.urlPublica + caminhoImagem + s.tokenMidia(tenant, l.Cliente, "imagem", campanha, dias)
}

// midiaLiberada aplica o prazo da mídia enviada antes da regra (conta do início dela) e o cancelamento da promoção, que vale
// para o que foi enviado até ali.
func midiaLiberada(ctx context.Context, tx pgx.Tx, l linkEmail) error {
	campanha := l.Campanha
	if campanha == nil && l.Midia == "mensagem" {
		if err := tx.QueryRow(ctx, `SELECT campanha_id FROM mk_envios WHERE id=$1`, l.Cliente).Scan(&campanha); err != nil && !errors.Is(err, pgx.ErrNoRows) {
			return err
		}
	}
	var liberada bool
	if err := tx.QueryRow(ctx, `SELECT ($1::bigint > 0 OR app_fim_do_dia(app_links_implantados_em() + make_interval(days => app_link_dias(app_tenant(), 'promocao'))) > now())
		AND NOT EXISTS (SELECT 1 FROM links_publicos WHERE campanha_id = $2 AND revogado_em IS NOT NULL
			AND ($1::bigint = 0 OR revogado_em >= to_timestamp($1::bigint / 1000000.0)))`, l.Emitido, campanha).Scan(&liberada); err != nil {
		return err
	}
	if !liberada {
		return linkpublico.Indisponivel()
	}
	return nil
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
	return ImagemCampanhaMarketing{URL: s.urlPublica + "/v1/publico/marketing/imagem/" + s.tokenMidia(p.TenantID, id, "imagem", nil, 2*365)}, nil
}

func (s *Service) lerMidiaCampanha(ctx context.Context, token, tipo string) ([]byte, string, error) {
	l, err := s.abrirLink(token, false, false)
	if err != nil || l.Midia != tipo {
		return nil, "", linkpublico.Indisponivel()
	}
	ctx = authctx.With(ctx, authctx.Principal{TenantID: l.Empresa, Tipo: "publico", Canal: "link"})
	var b []byte
	contentType := "text/html; charset=utf-8"
	err = s.db.Tx(ctx, func(tx pgx.Tx) error {
		if err := midiaLiberada(ctx, tx, l); err != nil {
			return err
		}
		if tipo == "imagem" {
			return nil
		}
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
	if err != nil || tipo != "imagem" {
		return b, contentType, err
	}
	if s.arquivos == nil {
		return nil, "", linkpublico.Indisponivel()
	}
	b, err = s.arquivos.Get(ctx, chaveImagem(l.Empresa, l.Cliente))
	if errors.Is(err, os.ErrNotExist) {
		return nil, "", linkpublico.Indisponivel()
	}
	return b, "", err // o tipo da imagem é reconhecido pelo handler (net/http fica fora do service)
}

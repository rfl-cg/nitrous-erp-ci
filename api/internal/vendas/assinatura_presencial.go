package vendas

// Assinatura presencial (VC-07 = LX-11): o cliente assina com o dedo na tela do vendedor. É o mesmo aceite do V-03
// (mesma tabela, mesmo hash do documento, mesmo estado «assinado»/«alterado»), com o traço em imagem e a localização opcional.

import (
	"bytes"
	"context"
	"encoding/base64"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/authctx"
	"nitrous/api/internal/platform/fotocampo"
	"nitrous/api/internal/platform/perms"
)

const (
	prefixoPNG       = "data:image/png;base64,"
	maxImagemAssinat = 256 << 10
)

var assinPNG = []byte{0x89, 'P', 'N', 'G', '\r', '\n', 0x1a, '\n'}

type AssinarPresencialInput struct {
	Nome         string     `json:"nome" minLength:"1" maxLength:"120" doc:"Signatário (o cliente do pedido, conforme exibido ao vendedor)"`
	Imagem       string     `json:"imagem" minLength:"40" maxLength:"360000" doc:"Traço em PNG, como data URL (data:image/png;base64,...), até 256 KB"`
	HashEsperado string     `json:"hash_esperado" minLength:"64" maxLength:"64" doc:"hash_atual do documento como o cliente o viu e assinou (o do orçamento criado). Se o documento mudou desde então, 409: mostre-o novamente e colha outra assinatura"`
	HashCliente  string     `json:"hash_cliente,omitempty" required:"false" maxLength:"64" doc:"SHA-256 do conteúdo do rascunho no aparelho, no momento do traço (auditoria; repetir o mesmo envio com o mesmo valor não duplica)"`
	Foto         string     `json:"foto,omitempty" required:"false" maxLength:"550000" doc:"Foto da fachada (opcional): JPEG como data URL, já reduzido no aparelho, até 400 KB"`
	ColhidaEm    *time.Time `json:"colhida_em,omitempty" required:"false" doc:"Instante do traço no aparelho"`
	Lat          *float64   `json:"lat,omitempty" required:"false" minimum:"-90" maximum:"90" doc:"Opcional: sem permissão de localização, fica vazio e a venda segue"`
	Lng          *float64   `json:"lng,omitempty" required:"false" minimum:"-180" maximum:"180"`
}

func (in AssinarPresencialInput) validar() (png, foto []byte, err error) {
	f := apperr.Fields{}
	if len(strings.Fields(in.Nome)) < 1 {
		f.Add("nome", "Informe quem assinou.")
	}
	if (in.Lat == nil) != (in.Lng == nil) {
		f.Add("lat", "Informe latitude e longitude juntas.")
	}
	foto, motivo := fotocampo.DecodificarJPEG(in.Foto)
	if motivo != "" {
		f.Add("foto", motivo)
	}
	if !strings.HasPrefix(in.Imagem, prefixoPNG) {
		f.Add("imagem", "A assinatura deve ser um PNG (data URL).")
	} else if b, err := base64.StdEncoding.DecodeString(in.Imagem[len(prefixoPNG):]); err != nil || !bytes.HasPrefix(b, assinPNG) {
		f.Add("imagem", "A imagem da assinatura não é um PNG válido.")
	} else if len(b) > maxImagemAssinat {
		f.Add("imagem", "A imagem da assinatura é grande demais (até 256 KB).")
	} else {
		png = b
	}
	return png, foto, f.Err()
}

// AssinarPresencial registra a assinatura colhida no aparelho do vendedor. Vale como aceite do documento como ele está agora, mas só se
// for o documento que o cliente viu (`hash_esperado` = hash_atual de quando o aparelho o mostrou): o servidor nunca assina «o que
// estiver lá» na hora do envio. Repetir o mesmo envio devolve o estado, sem duplicar; documento alterado depois da assinatura aceita
// uma nova (a antiga vai para o histórico).
func (s *Service) AssinarPresencial(ctx context.Context, etapa string, id uuid.UUID, in AssinarPresencialInput) (AssinaturaDoc, error) {
	// quem edita assina qualquer documento; quem só cria assina o que ele mesmo criou (conferido abaixo)
	if err := perms.Require(ctx, perm(etapa, "criar")+"|"+perm(etapa, "editar")); err != nil {
		return AssinaturaDoc{}, err
	}
	png, foto, err := in.validar()
	if err != nil {
		return AssinaturaDoc{}, err
	}
	var out AssinaturaDoc
	err = s.db.Tx(ctx, func(tx pgx.Tx) error {
		p, err := obterPedido(ctx, tx, id, true)
		if err != nil {
			return err
		}
		if err := conferirEtapaDoDocumento(etapa, p); err != nil {
			return err
		}
		pr := authctx.Atual(ctx)
		if !perms.Has(ctx, perm(etapa, "editar")) {
			var meu bool
			if err := tx.QueryRow(ctx, `SELECT created_by IS NOT DISTINCT FROM $2 FROM pedidos WHERE id = $1`, p.ID, pr.UserID).Scan(&meu); err != nil {
				return err
			}
			if !meu || pr.UserID == uuid.Nil {
				return apperr.Forbidden("Somente é possível colher a assinatura de documentos criados por você.")
			}
		}
		if situacaoCancela(p.Situacao) {
			return apperr.Conflict("Documento cancelado não pode ser assinado.")
		}
		a := alvoAssinatura{p.ID, p.Etapa, p.Situacao.ID}
		hash := hashPedido(p)
		est, err := assinaturaDoc(ctx, tx, a, hash)
		if err != nil {
			return err
		}
		// reenvio do mesmo traço (queda de rede depois de gravar): devolve o estado, mesmo que o documento tenha mudado nesse meio-tempo
		if est.AssinadoEm != nil && est.Tipo == "presencial" && in.HashCliente != "" {
			var mesmo bool
			if err := tx.QueryRow(ctx, `SELECT hash_cliente IS NOT DISTINCT FROM $2 AND hash = $3 FROM assinaturas WHERE pedido_id = $1 AND substituida_em IS NULL`, id, in.HashCliente, in.HashEsperado).Scan(&mesmo); err != nil {
				return err
			}
			if mesmo {
				out = est
				return nil
			}
		}
		if in.HashEsperado != hash {
			return apperr.Conflict("O documento foi alterado desde que o cliente o visualizou. Apresente-o novamente e colha outra assinatura.")
		}
		if est.Estado == AssinAssinado {
			return apperr.Conflict("Este documento já foi assinado. Cada documento tem uma única assinatura.")
		}
		var user any
		if pr.UserID != uuid.Nil {
			user = pr.UserID
		}
		out, err = gravarAceite(ctx, tx, a, hash, p.Observacoes, dadosAceite{Nome: in.Nome, Presencial: &aceitePresencial{
			Imagem: png, Foto: foto, Lat: in.Lat, Lng: in.Lng, HashCliente: in.HashCliente, ColhidaEm: in.ColhidaEm, UsuarioID: user}})
		return err
	})
	return out, err
}

// conferirEtapaDoDocumento garante que o documento é da etapa da rota (e da permissão conferida): uma venda não sai pela rota de
// orçamentos nem o contrário.
func conferirEtapaDoDocumento(etapa string, p Pedido) error {
	if etapa == Venda && p.Etapa != Venda || etapa == Orcamento && p.NumeroOrcamento == nil {
		return apperr.NotFound("Documento")
	}
	return nil
}

// ImagemAssinatura devolve o traço da assinatura presencial do documento.
func (s *Service) ImagemAssinatura(ctx context.Context, etapa string, id uuid.UUID) ([]byte, error) {
	return s.arquivoDaAssinatura(ctx, etapa, id, "Assinatura", `SELECT imagem FROM assinaturas WHERE pedido_id = $1 AND imagem IS NOT NULL AND substituida_em IS NULL`)
}

// FotoAssinatura devolve a foto da fachada colhida com a assinatura vigente (LX-11).
func (s *Service) FotoAssinatura(ctx context.Context, etapa string, id uuid.UUID) ([]byte, error) {
	return s.arquivoDaAssinatura(ctx, etapa, id, "Foto", `SELECT foto FROM assinaturas WHERE pedido_id = $1 AND foto IS NOT NULL AND substituida_em IS NULL`)
}

// arquivoDaAssinatura confere a permissão de ver a etapa, a empresa, a loja e a etapa do documento antes de ler o arquivo.
func (s *Service) arquivoDaAssinatura(ctx context.Context, etapa string, id uuid.UUID, oque, consulta string) ([]byte, error) {
	if err := perms.Require(ctx, perm(etapa, "ver")); err != nil {
		return nil, err
	}
	var b []byte
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		// o documento primeiro: confere a empresa e o acesso à loja dele (403 para quem é de outra loja)
		p, err := obterPedido(ctx, tx, id, false)
		if err != nil {
			return err
		}
		if err := conferirEtapaDoDocumento(etapa, p); err != nil {
			return err
		}
		// x:ok sql: a consulta é uma das duas literais acima; o id vai em $1
		err = tx.QueryRow(ctx, consulta, id).Scan(&b)
		if err == pgx.ErrNoRows {
			return apperr.NotFound(oque)
		}
		return err
	})
	return b, err
}

package notas

import (
	"bytes"
	"context"
	"encoding/json"
	"mime"
	"strings"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/authctx"
	"nitrous/api/internal/platform/perms"
)

// W-04: entrada de XML de NF-e de fornecedor pela API e pelo MCP, uma nota por chamada e idempotente pela chave de acesso.
// É o mesmo caminho do «Importar XML» da tela (importarNotaCompra): validação, gravação, auditoria e o evento
// nota_compra.recebida (a auditoria "nota_compra:importada" publica o evento) são os de lá.

// NotaCompraRecebida é a resposta do recebimento: a nota e se ela foi criada agora (true) ou já existia (false).
type NotaCompraRecebida struct {
	Criada bool       `json:"criada" doc:"true: a nota foi registrada agora; false: a chave já estava na loja (mesmo XML) e esta é a nota existente"`
	Nota   NotaCompra `json:"nota"`
}

const permissaoEntradaXML = "fiscal.compras.importar"

// ReceberXMLNotaCompra recebe o XML de uma NF-e. Mesma chave de acesso e mesmo XML: devolve a nota existente (criada=false).
// Mesma chave com XML diferente: 409. XML inválido: 422.
func (s *Service) ReceberXMLNotaCompra(ctx context.Context, nome string, xml []byte) (NotaCompraRecebida, error) {
	if err := perms.Require(ctx, permissaoEntradaXML); err != nil {
		return NotaCompraRecebida{}, err
	}
	if len(bytes.TrimSpace(xml)) == 0 {
		return NotaCompraRecebida{}, apperr.InvalidMsg("Envie o XML da NF-e.")
	}
	if nome == "" {
		nome = "nfe.xml"
	}
	r, err := s.importarNotaCompra(ctx, ArquivoXML{Nome: nome, Conteudo: xml}, true)
	if err != nil {
		return NotaCompraRecebida{}, err
	}
	var out NotaCompraRecebida
	err = s.db.Tx(ctx, func(tx pgx.Tx) error {
		if r.Status == "importada" && r.NotaID != nil {
			out.Criada = true
			var err error
			out.Nota, err = obterCompra(ctx, tx, *r.NotaID)
			return err
		}
		// O INSERT encontrou a mesma chave na loja. Confere o conteúdo gravado.
		var existente string
		var nid uuid.UUID
		err := tx.QueryRow(ctx, `SELECT id, xml FROM notas_compras WHERE loja_id = $1 AND chave = $2 AND deleted_at IS NULL`, authctx.Atual(ctx).LojaID, r.Chave).Scan(&nid, &existente)
		if err == pgx.ErrNoRows {
			return apperr.Conflict("A nota com esta chave foi removida durante o recebimento. Envie o XML novamente.")
		}
		if err != nil {
			return err
		}
		if !mesmoXML(existente, xml) {
			return apperr.Conflict("Já existe uma nota com esta chave de acesso e outro conteúdo de XML. Confira a chave antes de reenviar.")
		}
		out.Nota, err = obterCompra(ctx, tx, nid)
		return err
	})
	return out, err
}

// mesmoXML compara o XML guardado com o recebido ignorando espaços nas pontas e o fim de linha (CRLF x LF).
func mesmoXML(guardado string, recebido []byte) bool {
	norm := func(b []byte) []byte { return bytes.TrimSpace(bytes.ReplaceAll(b, []byte("\r\n"), []byte("\n"))) }
	return bytes.Equal(norm([]byte(guardado)), norm(recebido))
}

// XMLEntradaIn aceita o XML cru (application/xml) ou JSON {"xml": "..."}.
type XMLEntradaIn struct {
	ContentType string `header:"Content-Type"`
	RawBody     []byte
}

func (in XMLEntradaIn) xml() ([]byte, error) {
	tipo, _, _ := mime.ParseMediaType(in.ContentType)
	if strings.HasSuffix(tipo, "json") {
		var j struct {
			XML  string `json:"xml"`
			Nome string `json:"nome"`
		}
		if err := json.Unmarshal(in.RawBody, &j); err != nil {
			return nil, apperr.InvalidMsg("Corpo JSON inválido: envie {\"xml\": \"<nfeProc>…\"}.")
		}
		return []byte(j.XML), nil
	}
	return in.RawBody, nil
}

// maxCorpoEntradaXML acomoda os escapes JSON e o envelope REST de um XML de 5 MiB.
const maxCorpoEntradaXML = 32 << 20

const OperacaoEntradaXML = "receber-xml-nota-compra"

// ProtocoloValido diz se o XML é uma NF-e autorizada com protocolo cuja chave confere com a da nota (o mesmo teste do recebimento da W-04).
// A entrada por e-mail (CON-10) só importa direto o que passa aqui: o remetente do e-mail não prova nada.
func ProtocoloValido(conteudo []byte) bool {
	l, err := lerNFeXML(conteudo)
	return err == nil && l.conferirProtocolo() == nil
}

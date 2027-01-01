package notasservico

// Impressão (um PDF) e exportação dos XML (um ZIP) das notas marcadas na lista.

import (
	"archive/zip"
	"bytes"
	"context"
	"fmt"
	"slices"
	"strconv"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/shopspring/decimal"

	"nitrous/api/internal/aprovacao"
	"nitrous/api/internal/fiscal/danfse"
	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/br"
	"nitrous/api/internal/platform/num"
	"nitrous/api/internal/platform/perms"
)

// Limites do lote: o arquivo é montado em memória, e cada DANFSe pode trazer a logomarca da loja.
const (
	maxDANFSeLote = 50
	maxXMLsNFSe   = 500
	maxBytesLote  = 100 << 20
)

func semRepetidos(ids []uuid.UUID, max int, verbo string) ([]uuid.UUID, error) {
	var out []uuid.UUID
	for _, id := range ids {
		if !slices.Contains(out, id) {
			out = append(out, id)
		}
	}
	if len(out) == 0 {
		return nil, apperr.InvalidMsg("Selecione as notas.")
	}
	if len(out) > max {
		return nil, apperr.InvalidMsg(fmt.Sprintf("%s no máximo %d notas por vez.", verbo, max))
	}
	return out, nil
}

// DANFSeLote junta o DANFSe das notas marcadas num PDF só, com as mesmas permissões da impressão de uma nota.
func (s *Service) DANFSeLote(ctx context.Context, ids []uuid.UUID) ([]byte, string, error) {
	if err := perms.ExigirImpressao(ctx, "fiscal.nfse"); err != nil {
		return nil, "", err
	}
	if err := perms.Require(ctx, "fiscal.nfse.ver"); err != nil {
		return nil, "", err
	}
	ids, err := semRepetidos(ids, maxDANFSeLote, "Imprima")
	if err != nil {
		return nil, "", err
	}
	docs := make([]*danfse.Documento, 0, len(ids))
	for _, id := range ids {
		d, _, err := s.documentoDANFSe(ctx, id)
		if err != nil {
			return nil, "", err
		}
		docs = append(docs, d)
	}
	pdf, err := danfse.PDFVarios(docs)
	if err != nil {
		return nil, "", err
	}
	if len(pdf) > maxBytesLote {
		return nil, "", apperr.InvalidMsg("O arquivo ficou grande demais: imprima menos notas por vez.")
	}
	return pdf, "DANFSe-" + br.Hoje() + ".pdf", nil
}

type notaXML struct {
	loja                                         uuid.UUID
	status, numeroNFSe, chave, xml, evento, nome string
	numero                                       int64
	substituida                                  bool
	emissao                                      time.Time
	valor                                        decimal.Decimal
}

// ExportarXMLs devolve um ZIP com o XML de cada NFS-e emitida (e o do evento de cancelamento, quando houver). Passa pelo guarda
// único de exportação (motivo, aprovação de outra pessoa e origem), como as demais listas.
func (s *Service) ExportarXMLs(ctx context.Context, ids []uuid.UUID, ps aprovacao.PedidoSaida) ([]byte, string, error) {
	if err := perms.Require(ctx, "fiscal.nfse.exportar"); err != nil {
		return nil, "", err
	}
	ids, err := semRepetidos(ids, maxXMLsNFSe, "Exporte")
	if err != nil {
		return nil, "", err
	}
	var notasXML []notaXML
	if err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		rows, err := tx.Query(ctx, `SELECT loja_id, status, coalesce(numero_nfse,''), coalesce(chave,''), coalesce(xml,''), coalesce(xml_evento,''), coalesce(tomador->>'nome',''), numero, emissao, valor_servicos,
				EXISTS (SELECT 1 FROM notas_servico s WHERE s.substitui_id = o.id AND s.autorizada_em IS NOT NULL)
			FROM notas_servico o WHERE id = ANY($1) AND deleted_at IS NULL ORDER BY emissao, numero`, ids)
		if err != nil {
			return err
		}
		notasXML, err = pgx.CollectRows(rows, func(r pgx.CollectableRow) (notaXML, error) {
			var n notaXML
			err := r.Scan(&n.loja, &n.status, &n.numeroNFSe, &n.chave, &n.xml, &n.evento, &n.nome, &n.numero, &n.emissao, &n.valor, &n.substituida)
			return n, err
		})
		if err != nil {
			return err
		}
		if len(notasXML) != len(ids) {
			return apperr.NotFound("Nota de serviço")
		}
		var conferidas []uuid.UUID
		for _, n := range notasXML {
			if !slices.Contains(conferidas, n.loja) {
				if err := perms.RequireLoja(ctx, tx, n.loja); err != nil {
					return err
				}
				conferidas = append(conferidas, n.loja)
			}
		}
		return nil
	}); err != nil {
		return nil, "", err
	}
	cabecalho := []string{"Número", "Chave", "Tomador", "Valor", "Situação"}
	linhas := make([][]string, 0, len(notasXML))
	for _, n := range notasXML {
		if !temDANFSe(n.status) || n.xml == "" {
			return nil, "", apperr.Conflict("Selecione somente notas emitidas (aprovadas ou canceladas).")
		}
		situacao := n.status
		if n.status == Cancelada && n.substituida {
			situacao = "substituída"
		}
		linhas = append(linhas, []string{n.numeroNFSe, n.chave, n.nome, num.S2(n.valor), situacao})
	}
	if _, err := aprovacao.NewService(s.db).ProtegerSaida(ctx, aprovacao.Saida{Modulo: "fiscal", Titulo: "XMLs de NFS-e", Cabecalho: cabecalho, Linhas: linhas, Motivo: ps.Motivo, Pedir: ps.Pedir}); err != nil || ps.Pedir {
		return nil, "", err
	}
	var b bytes.Buffer
	pasta := zip.NewWriter(&b)
	total := 0
	gravar := func(nome, conteudo string) error {
		if total += len(conteudo); total > maxBytesLote {
			return apperr.InvalidMsg("O arquivo ficou grande demais: exporte menos notas por vez.")
		}
		w, err := pasta.CreateHeader(&zip.FileHeader{Name: nome, Method: zip.Deflate})
		if err != nil {
			return err
		}
		_, err = w.Write([]byte(conteudo))
		return err
	}
	for _, n := range notasXML {
		nome := n.chave
		if nome == "" {
			nome = "DPS-" + strconv.FormatInt(n.numero, 10)
		}
		// A que deixou de valer é reconhecida pelo nome: a substituída não tem XML de evento que a denuncie.
		marca := ""
		if n.status == Cancelada {
			marca = "-cancelada"
			if n.substituida {
				marca = "-substituida"
			}
		}
		if err := gravar("NFSe-"+nome+marca+".xml", n.xml); err != nil {
			return nil, "", err
		}
		if n.evento != "" {
			if err := gravar("NFSe-"+nome+"-evento.xml", n.evento); err != nil {
				return nil, "", err
			}
		}
	}
	if err := pasta.Close(); err != nil {
		return nil, "", err
	}
	return b.Bytes(), "xml-nfse-" + br.Hoje() + ".zip", nil
}

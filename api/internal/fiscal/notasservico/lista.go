package notasservico

import (
	"context"
	"fmt"
	"nitrous/api/internal/platform/db"
	"nitrous/api/internal/platform/num"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/shopspring/decimal"

	"nitrous/api/internal/fiscal/sefaz"
	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/authctx"
	"nitrous/api/internal/platform/br"
	"nitrous/api/internal/platform/busca"
	"nitrous/api/internal/platform/perms"
)

type FiltroNotasServico struct {
	Q         string `query:"q" doc:"Tomador, CPF/CNPJ, número, natureza ou descrição"`
	LojaID    string `query:"loja_id" doc:"Padrão: loja atual"`
	RPS       int64  `query:"rps" doc:"Número da DPS (o RPS)"`
	Numero    string `query:"numero" doc:"Número da NFS-e"`
	Nome      string `query:"nome" doc:"Razão social ou nome do tomador"`
	Documento string `query:"documento" doc:"CPF ou CNPJ do tomador"`
	ClienteID string `query:"cliente_id" doc:"Só as notas em que este cadastro é o tomador"`
	De        string `query:"de" doc:"Data de emissão inicial (AAAA-MM-DD)"`
	Ate       string `query:"ate" doc:"Data de emissão final (AAAA-MM-DD)"`
	Situacao  string `query:"situacao" enum:"aberta,enviando,aprovada,reprovada,cancelada,denegada," doc:"Situação da nota"`
	Sort      string `query:"sort" enum:"numero,data,tomador,valor," doc:"Ordenação (padrão: data)"`
	Order     string `query:"order" enum:"asc,desc," doc:"Sentido (padrão: desc)"`
	Page      int    `query:"page" default:"1" minimum:"1"`
	PerPage   int    `query:"per_page" minimum:"1" maximum:"500"`
}

type NotaServicoResumo struct {
	ID           uuid.UUID  `json:"id"`
	Serie        int        `json:"serie"`
	Numero       int64      `json:"numero" doc:"Número da DPS (o RPS)"`
	NumeroNFSe   string     `json:"numero_nfse"`
	Origem       string     `json:"origem"`
	Status       string     `json:"status"`
	Ambiente     int        `json:"ambiente"`
	Emissao      time.Time  `json:"emissao"`
	TomadorNome  string     `json:"tomador_nome"`
	NaturezaNome string     `json:"natureza_nome"`
	Valor        string     `json:"valor" doc:"Valor dos serviços"`
	Liquido      string     `json:"liquido"`
	LojaNome     string     `json:"loja_nome"`
	PedidoID     *uuid.UUID `json:"pedido_id"`
	PedidoNumero *int64     `json:"pedido_numero"`
	Chave        string     `json:"chave"`
	Simulada     bool       `json:"simulada"`
	Editavel     bool       `json:"editavel"`
	SubstituiID  *uuid.UUID `json:"substitui_id,omitempty" doc:"Nota que esta substitui"`

	VerificacaoXML *sefaz.VerificacaoXML `json:"verificacao_xml,omitempty" doc:"Resultado da verificação da assinatura do XML recebido"`
}

type PaginaNotasServico struct {
	Items    []NotaServicoResumo `json:"items"`
	Total    int                 `json:"total"`
	Soma     string              `json:"soma" doc:"Soma dos valores filtrados"`
	Page     int                 `json:"page"`
	PerPage  int                 `json:"per_page"`
	UltimoEm *time.Time          `json:"ultimo_em" doc:"Emissão da nota mais recente da loja, sem o período"`
}

// acentosDe e acentosPara alimentam translate() para comparar nomes sem acento (o Postgres da casa não tem a extensão unaccent).
const (
	acentosDe   = "ÁÀÂÃÄÉÈÊËÍÌÎÏÓÒÔÕÖÚÙÛÜÇÑáàâãäéèêëíìîïóòôõöúùûüçñ"
	acentosPara = "AAAAAEEEEIIIIOOOOOUUUUCNaaaaaeeeeiiiiooooouuuucn"
)

func (s *Service) Listar(ctx context.Context, fl FiltroNotasServico) (PaginaNotasServico, error) {
	if err := perms.Require(ctx, "fiscal.nfse.ver"); err != nil {
		return PaginaNotasServico{}, err
	}
	page, per := fl.Page, fl.PerPage
	j := s.db.Janela(ctx, page, per, 500)
	page, per = j.Page, j.Per
	out := PaginaNotasServico{Items: []NotaServicoResumo{}, Page: page, PerPage: per, Soma: "0.00"}
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		loja, err := perms.LojaDoFiltro(ctx, tx, fl.LojaID)
		if err != nil {
			return err
		}
		f := apperr.Fields{}
		c := db.NovasCondicoes("n.deleted_at IS NULL", "n.loja_id = $1").ComArgs(loja)
		if fl.RPS > 0 {
			c.Add("n.numero = ?", fl.RPS)
		}
		if n := strings.TrimSpace(fl.Numero); n != "" {
			c.Add("coalesce(n.numero_nfse,'') LIKE ?", db.Contem(n))
		}
		de, ate := br.PeriodoAceito(f, fl.De, fl.Ate)
		c.AddPeriodoDia("n.emissao", de, ate)
		if err := f.Err(); err != nil {
			return err
		}
		if fl.Situacao != "" {
			c.Add("n.status = ?", fl.Situacao)
		}
		if q := br.Normalize(fl.Nome); q != "" {
			// O nome gravado tem acento e o termo já veio sem: tira os acentos do lado do banco (translate, que não depende do locale).
			c.Add("lower(translate("+busca.NomeNoSuporte(ctx, "coalesce(n.tomador->>'nome','')")+", '"+acentosDe+"', '"+acentosPara+"')) LIKE ?", db.Contem(q))
		}
		cliente, temCliente := db.IDFiltro(f, "cliente_id", fl.ClienteID)
		if err := f.Err(); err != nil {
			return err
		}
		if temCliente {
			c.Add("n.tomador_id = ?", cliente)
		}
		if d := br.Doc(fl.Documento); c.Digitado(fl.Documento, d) {
			c.Add("coalesce(n.tomador->>'documento','') LIKE ?", db.Contem(d))
		}
		if q := strings.TrimSpace(fl.Q); q != "" {
			col := "n.busca"
			if authctx.Atual(ctx).Suporte != nil { // CD-17: n.busca leva o documento e a descrição do serviço, que o suporte não vê
				col = busca.SemAcento("(coalesce(n.numero::text,'') || ' ' || coalesce(n.numero_nfse,'') || ' ' || " + busca.NomeNoSuporte(ctx, "coalesce(n.tomador->>'nome','')") + ")")
			}
			c.Add(col+" LIKE ?", db.Contem(br.Normalize(q)))
		}
		w := strings.Join(c.Onde, " AND ")
		var soma decimal.Decimal
		if err := tx.QueryRow(ctx, `SELECT count(*), coalesce(sum(n.valor_servicos),0) FROM notas_servico n WHERE `+w, c.Args...).Scan(&out.Total, &soma); err != nil {
			return err
		}
		out.Soma = num.S2(soma)
		// max() sempre devolve uma linha (nula sem notas); erro de banco volta em vez de «sem nota recente» (ROB-51)
		if _, err := db.Opcional(tx.QueryRow(ctx, `SELECT max(emissao) FROM notas_servico WHERE deleted_at IS NULL AND loja_id = $1`, loja), &out.UltimoEm); err != nil {
			return err
		}
		col := map[string]string{"numero": "n.numero", "data": "n.emissao", "tomador": "lower(coalesce(n.tomador->>'nome',''))", "valor": "n.valor_servicos"}[fl.Sort]
		if col == "" {
			col = "n.emissao"
		}
		dir := db.Direcao(fl.Order != "asc")
		limite, argsJ := j.SQLParam(c.Proximo())
		c.Args = append(c.Args, argsJ...)
		// x:ok sql: ordem vem de mapa fechado do arquivo (chave desconhecida cai no padrão) e a direção só ASC/DESC; w com $n; limite/janela por inteiros (db.Janela/SQLJanela), nunca texto
		rows, err := tx.Query(ctx, fmt.Sprintf(`SELECT n.id, n.serie, n.numero, coalesce(n.numero_nfse,''), n.origem, n.status, n.ambiente::int, n.emissao, coalesce(n.tomador->>'nome',''), n.natureza,
				n.valor_servicos, n.total_liquido, l.nome, n.pedido_id, p.numero_venda, coalesce(n.chave,''), n.simulada, n.verificacao_xml, n.substitui_id
			FROM notas_servico n JOIN lojas l ON l.id = n.loja_id LEFT JOIN pedidos p ON p.id = n.pedido_id
			WHERE %s ORDER BY %s %s, n.numero DESC%s`, w, col, dir, limite), c.Args...)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var r NotaServicoResumo
			var natureza string
			var valor, liquido decimal.Decimal
			if err := rows.Scan(&r.ID, &r.Serie, &r.Numero, &r.NumeroNFSe, &r.Origem, &r.Status, &r.Ambiente, &r.Emissao, &r.TomadorNome, &natureza, &valor, &liquido, &r.LojaNome, &r.PedidoID, &r.PedidoNumero, &r.Chave, &r.Simulada, &r.VerificacaoXML, &r.SubstituiID); err != nil {
				return err
			}
			r.NaturezaNome, r.Valor, r.Liquido = nomeNatureza(natureza), num.S2(valor), num.S2(liquido)
			r.Editavel = r.Status == Aberta || r.Status == Reprovada
			out.Items = append(out.Items, r)
		}
		return rows.Err()
	})
	return out, err
}

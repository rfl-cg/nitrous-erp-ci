package notas

import (
	"context"
	"fmt"
	"nitrous/api/internal/platform/db"
	"nitrous/api/internal/platform/linkpublico"
	"nitrous/api/internal/platform/num"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/shopspring/decimal"

	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/authctx"
	"nitrous/api/internal/platform/br"
	"nitrous/api/internal/platform/busca"
	"nitrous/api/internal/platform/perms"
)

type FiltroNotas struct {
	Q         string `query:"q" doc:"Destinatário, CPF/CNPJ, natureza, número ou chave de acesso"`
	LojaID    string `query:"loja_id" doc:"Padrão: loja atual"`
	Numero    int64  `query:"numero"`
	PedidoID  string `query:"pedido_id" doc:"Só as notas desta venda"`
	ClienteID string `query:"cliente_id" doc:"Só as notas em que este cadastro é o destinatário"`
	De        string `query:"de" doc:"Data de emissão inicial (AAAA-MM-DD)"`
	Ate       string `query:"ate" doc:"Data de emissão final (AAAA-MM-DD)"`
	Situacao  string `query:"situacao" enum:"rascunho,autorizada,cancelada,rejeitada,denegada,inutilizada," doc:"Situação da nota"`
	Nome      string `query:"nome" doc:"Razão social ou nome do destinatário"`
	Documento string `query:"documento" doc:"CPF ou CNPJ do destinatário"`
	Sort      string `query:"sort" enum:"numero,data,destinatario,valor," doc:"Ordenação (padrão: data)"`
	Order     string `query:"order" enum:"asc,desc," doc:"Sentido (padrão: desc)"`
	Page      int    `query:"page" default:"1" minimum:"1"`
	PerPage   int    `query:"per_page" minimum:"1" maximum:"500"`

	SubstitutaDe string `query:"substituta_de" doc:"Busca NFC-e de contingência elegíveis para substituir esta nota original na mesma loja"`
}

type NotaResumo struct {
	DevolucaoVinculada bool       `json:"devolucao_vinculada,omitempty" required:"false"`
	Contingencia       string     `json:"contingencia,omitempty" required:"false" doc:"NF-e no servidor reserva: svc (emitida por ele), substituida (tentativa normal a conciliar) ou duplicada (as duas autorizadas)"`
	ID                 uuid.UUID  `json:"id"`
	Modelo             int        `json:"modelo"`
	Serie              int        `json:"serie"`
	Numero             int64      `json:"numero"`
	Origem             string     `json:"origem"`
	Status             string     `json:"status"`
	Emissao            time.Time  `json:"emissao"`
	DestinatarioNome   string     `json:"destinatario_nome"`
	NaturezaNome       string     `json:"natureza_nome"`
	TipoOperacao       int        `json:"tipo_operacao" doc:"0 entrada, 1 saída"`
	Ambiente           int        `json:"ambiente" enum:"1,2" doc:"Ambiente reservado pela nota: 1 produção (tem valor fiscal), 2 homologação"`
	Total              string     `json:"total"`
	LojaNome           string     `json:"loja_nome"`
	PedidoID           *uuid.UUID `json:"pedido_id"`
	PedidoNumero       *int64     `json:"pedido_numero"`
	Chave              string     `json:"chave"`
	Editavel           bool       `json:"editavel"`
	Motivo             string     `json:"motivo" doc:"Retorno da SEFAZ (rejeição, denegação…)"`
	Simulado           bool       `json:"simulado" doc:"Emitida pelo emissor simulado: sem valor fiscal"`
	ComAlerta          bool       `json:"com_alerta" doc:"Autorizada com alerta da SEFAZ (cStat 120): a situação continua autorizada"`
	Token              string     `json:"token"`
	Financeiro         string     `json:"financeiro" enum:",receber,pagar,venda" doc:"receber ou pagar = a nota lançou contas próprias desse tipo; venda = o financeiro é o da venda de origem; vazio: sem contas"`
}

// contingenciaNFeSQL é o selo da lista para a NF-e do servidor reserva (vazio nas demais notas).
const contingenciaNFeSQL = `CASE WHEN n.modelo <> 55 THEN '' WHEN ` + duplicidadeNFeSQL + ` THEN 'duplicada'
	WHEN n.contingencia_substituta_id IS NOT NULL AND n.emissao_incerta THEN 'substituida'
	WHEN n.forma_emissao IN (6,7) THEN 'svc' ELSE '' END`

type PaginaNotasFiscais struct {
	Items    []NotaResumo `json:"items"`
	Total    int          `json:"total"`
	Soma     string       `json:"soma" doc:"Soma dos valores filtrados"`
	Page     int          `json:"page"`
	PerPage  int          `json:"per_page"`
	UltimoEm *time.Time   `json:"ultimo_em" doc:"Emissão da nota mais recente da loja, sem o período"`
}

func (s *Service) Listar(ctx context.Context, modelo int, fl FiltroNotas) (PaginaNotasFiscais, error) {
	if err := modeloValido(modelo); err != nil {
		return PaginaNotasFiscais{}, err
	}
	if err := perms.Require(ctx, "fiscal.notas.ver"); err != nil {
		return PaginaNotasFiscais{}, err
	}
	page, per := fl.Page, fl.PerPage
	j := s.db.Janela(ctx, page, per, 500)
	page, per = j.Page, j.Per
	out := PaginaNotasFiscais{Items: []NotaResumo{}, Page: page, PerPage: per, Soma: "0.00"}
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		loja, err := perms.LojaDoFiltro(ctx, tx, fl.LojaID)
		if err != nil {
			return err
		}
		f := apperr.Fields{}
		c := db.NovasCondicoes("n.deleted_at IS NULL", "n.modelo = $1", "n.loja_id = $2").ComArgs(modelo, loja)
		if fl.SubstitutaDe != "" {
			id, err := uuid.Parse(fl.SubstitutaDe)
			if err != nil {
				return apperr.InvalidMsg("Informe o identificador da NFC-e original.")
			}
			original, err := s.lerNota(ctx, tx, id, NFCe)
			if err != nil {
				return err
			}
			limite := s.prazoSubstituicao(original)
			if modelo != NFCe || original.LojaID != loja || limite == nil || time.Now().After(*limite) {
				return apperr.InvalidMsg("A NFC-e original não está elegível para cancelamento por substituição nesta loja.")
			}
			c.Add("EXISTS (SELECT 1 FROM notas_fiscais o WHERE o.id = ? AND "+substitutaElegivelSQL+")", id)
		}
		if fl.Numero > 0 {
			c.Add("n.numero = ?", fl.Numero)
		}
		if id, ok := db.IDFiltro(f, "pedido_id", fl.PedidoID); ok {
			c.Add("n.pedido_id = ?", id)
		}
		filtrosComunsDaNota(ctx, c, f, fl.De, fl.Ate, fl.Situacao, fl.ClienteID, fl.Q)
		if err := f.Err(); err != nil {
			return err
		}
		if q := br.Normalize(fl.Nome); q != "" {
			c.Add("lower(coalesce("+busca.NomeNoSuporte(ctx, "n.destinatario->>'nome'")+",'')) LIKE ?", db.Contem(q))
		}
		if d := br.Doc(fl.Documento); c.Digitado(fl.Documento, d) {
			c.Add("coalesce(n.destinatario->>'documento','') LIKE ?", db.Contem(d))
		}
		w := strings.Join(c.Onde, " AND ")
		var soma decimal.Decimal
		if err := tx.QueryRow(ctx, `SELECT count(*), coalesce(sum(n.total),0) FROM notas_fiscais n WHERE `+w, c.Args...).Scan(&out.Total, &soma); err != nil {
			return err
		}
		out.Soma = num.S2(soma)
		// max() sempre devolve uma linha (nula sem notas); erro de banco volta em vez de «sem nota recente» (ROB-51)
		if _, err := db.Opcional(tx.QueryRow(ctx, `SELECT max(emissao) FROM notas_fiscais WHERE deleted_at IS NULL AND modelo = $1 AND loja_id = $2`, modelo, loja), &out.UltimoEm); err != nil {
			return err
		}
		col := map[string]string{"numero": "n.numero", "data": "n.emissao", "destinatario": "lower(coalesce(n.destinatario->>'nome',''))", "valor": "n.total"}[fl.Sort]
		if col == "" {
			col = "n.emissao"
		}
		dir := db.Direcao(fl.Order != "asc")
		limite, argsJ := j.SQLParam(c.Proximo())
		c.Args = append(c.Args, argsJ...)
		// x:ok sql: ordem vem de mapa fechado do arquivo (chave desconhecida cai no padrão) e a direção só ASC/DESC; w com $n; limite/janela por inteiros (db.Janela/SQLJanela), nunca texto
		rows, err := tx.Query(ctx, fmt.Sprintf(`SELECT n.id, n.modelo::int, n.serie, n.numero, n.origem, n.status, n.emissao, coalesce(n.destinatario->>'nome',''), n.natureza_nome, n.tipo_operacao::int, n.total, l.nome,
				n.pedido_id, p.numero_venda, coalesce(n.chave,''), `+motivoNotaSQL+`, n.simulado, app_token_claro(n.token), n.emissao_incerta, n.ambiente::int,
				(n.finalidade=4 AND num_nonnulls(n.devolucao_venda_id,n.devolucao_compra_id)>0), `+ComAlertaSQL+`, `+contingenciaNFeSQL+`,
				CASE WHEN n.pedido_id IS NOT NULL THEN 'venda'
					ELSE coalesce((SELECT x.tipo FROM lancamentos x WHERE x.origem = 'nota' AND x.origem_id = n.id AND x.deleted_at IS NULL LIMIT 1), '') END
			FROM notas_fiscais n JOIN lojas l ON l.id = n.loja_id LEFT JOIN pedidos p ON p.id = n.pedido_id
			WHERE %s ORDER BY %s %s, n.numero DESC%s`, w, col, dir, limite), c.Args...)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var r NotaResumo
			var total decimal.Decimal
			var incerta bool
			if err := rows.Scan(&r.ID, &r.Modelo, &r.Serie, &r.Numero, &r.Origem, &r.Status, &r.Emissao, &r.DestinatarioNome, &r.NaturezaNome, &r.TipoOperacao, &total, &r.LojaNome, &r.PedidoID, &r.PedidoNumero, &r.Chave, &r.Motivo, &r.Simulado, &r.Token, &incerta, &r.Ambiente, &r.DevolucaoVinculada, &r.ComAlerta, &r.Contingencia, &r.Financeiro); err != nil {
				return err
			}
			r.Total, r.Editavel = num.S2(total), (r.Status == "rascunho" || r.Status == "rejeitada") && !incerta
			out.Items = append(out.Items, r)
		}
		if err := rows.Err(); err != nil {
			return err
		}
		ids := make([]uuid.UUID, len(out.Items))
		for i, r := range out.Items {
			ids[i] = r.ID
		}
		tokens, err := s.links.Tokens(ctx, tx, linkpublico.Nota, ids)
		if err != nil {
			return err
		}
		for i, id := range ids {
			out.Items[i].Token = tokens[id]
		}
		return nil
	})
	return out, err
}

// filtrosComunsDaNota são os filtros que a lista de notas e a fila de contingência aceitam: emissão, situação, destinatário e
// texto, sobre `notas_fiscais n`. O que não dá para ler vira erro em f; quem chama confere f.Err() antes de consultar.
func filtrosComunsDaNota(ctx context.Context, c *db.Condicoes, f apperr.Fields, de, ate, situacao, clienteID, q string) {
	de, ate = br.PeriodoAceito(f, de, ate)
	c.AddPeriodoDia("n.emissao", de, ate)
	if situacao != "" {
		c.Add("n.status = ?", situacao)
	}
	if cliente, ok := db.IDFiltro(f, "cliente_id", clienteID); ok {
		c.Add("n.destinatario_id = ?", cliente)
	}
	if q = strings.TrimSpace(q); q != "" {
		if d := br.Doc(q); len(d) == 44 {
			c.Add("n.chave = ?", d)
		} else {
			col := "n.busca"
			if authctx.Atual(ctx).Suporte != nil { // CD-17: n.busca leva o documento; o suporte procura por número, natureza e nome
				col = busca.SemAcento("(coalesce(n.numero::text,'') || ' ' || coalesce(n.natureza_nome,'') || ' ' || " + busca.NomeNoSuporte(ctx, "coalesce(n.destinatario->>'nome','')") + ")")
			}
			c.Add(col+" LIKE ?", db.Contem(br.Normalize(q)))
		}
	}
}

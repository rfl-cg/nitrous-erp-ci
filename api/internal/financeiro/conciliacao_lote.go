package financeiro

import (
	"context"
	"errors"
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/shopspring/decimal"

	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/audit"
	"nitrous/api/internal/platform/authctx"
	"nitrous/api/internal/platform/br"
	"nitrous/api/internal/platform/db"
	"nitrous/api/internal/platform/num"
	"nitrous/api/internal/platform/perms"
)

// OE-14: conciliação em lote e linha dividida em vários lançamentos.
//
// Um lote roda numa transação só. Cada linha corre dentro de um savepoint: a que falha (período fechado, lançamento já
// quitado, falta de permissão…) é anotada com o motivo e não derruba as outras. No modo padrão, qualquer falha desfaz o lote
// inteiro (nada fica conciliado pela metade); com `parcial`, as linhas que deram certo ficam e as outras são relatadas.
// A mesma execução serve para simular (`simular`): tudo é feito e depois desfeito, então o resultado mostrado é exatamente
// o que a confirmação faria, inclusive as recusas.

type ConciliarLoteInput struct {
	CodigoGerente string      `json:"codigo_gerente,omitempty" required:"false" writeOnly:"true" doc:"Libera o que excede o seu teto de pagamentos do dia (módulo de permissões ativo)"`
	LinhaIDs      []uuid.UUID `json:"linha_ids,omitempty" required:"false" maxItems:"500" doc:"Linhas escolhidas (aceita a proposta de cada uma). Vazio com limite = todas as pendentes dentro do limite"`
	Limite        int         `json:"limite,omitempty" required:"false" minimum:"1" maximum:"100" doc:"Aceita as linhas pendentes com confiança igual ou maior que este percentual. Com linha_ids, apenas as escolhidas que atingem o limite"`
	Parcial       bool        `json:"parcial,omitempty" required:"false" doc:"false (padrão): se uma linha falhar, nada é conciliado e as falhas são relatadas. true: concilia as que dão certo e relata as outras"`
	Simular       bool        `json:"simular,omitempty" required:"false" doc:"Mostra o que o lote faria, com as recusas, sem gravar nada"`
}

type ItemLote struct {
	LinhaID   uuid.UUID `json:"linha_id"`
	Data      string    `json:"data"`
	Descricao string    `json:"descricao"`
	Valor     string    `json:"valor" doc:"Positivo = entrou na conta; negativo = saiu"`
	Acao      string    `json:"acao" enum:"baixar,criar,cartao," doc:"Vazio quando a linha não tinha proposta"`
	Origem    string    `json:"origem" enum:"regra,sugestao,tolerancia,cartao,"`
	Pontos    int       `json:"pontos"`
	RegraNome string    `json:"regra_nome"`
	Destino   string    `json:"destino" doc:"Lançamento com que a linha casa, ou a categoria do lançamento criado"`
	Situacao  string    `json:"situacao" enum:"conciliada,simulada,revertida,falha,desfeita" doc:"revertida = estava certa, mas o lote foi desfeito porque outra linha falhou"`
	Motivo    string    `json:"motivo" doc:"Por que a linha falhou"`
	// PedeCodigo: a linha passa do teto de pagamentos do dia e o código de gerente a libera.
	PedeCodigo bool `json:"pede_codigo_gerente,omitempty" required:"false" doc:"A falha é o teto de pagamentos do dia e o código de gerente libera"`
}

type ResultadoLote struct {
	LoteID      *uuid.UUID `json:"lote_id" doc:"Vazio quando nada foi gravado"`
	Modo        string     `json:"modo" enum:"aplicado,simulado,revertido" doc:"aplicado = gravado (com parcial, apenas as linhas concluídas sem erro); simulado = nada foi gravado, a pedido; revertido = nada foi gravado porque alguma linha falhou"`
	Solicitadas int        `json:"solicitadas"`
	Conciliadas int        `json:"conciliadas" doc:"Linhas conciliadas (ou, na simulação, que seriam)"`
	Falhas      int        `json:"falhas"`
	Criados     int        `json:"criados" doc:"Lançamentos criados a partir das linhas"`
	Baixados    int        `json:"baixados" doc:"Lançamentos baixados (inclui os criados)"`
	Total       string     `json:"total" doc:"Soma dos valores movimentados"`
	Itens       []ItemLote `json:"itens"`
}

type LoteConciliacao struct {
	ID          uuid.UUID  `json:"id"`
	ExtratoID   uuid.UUID  `json:"extrato_id"`
	Origem      string     `json:"origem" enum:"selecionadas,limite,importacao"`
	Limite      *int       `json:"limite"`
	Linhas      int        `json:"linhas" doc:"Linhas conciliadas por este lote"`
	Restantes   int        `json:"restantes" doc:"Quantas dessas continuam conciliadas (desfazer individualmente remove do lote)"`
	Criados     int        `json:"criados"`
	Baixados    int        `json:"baixados"`
	Total       string     `json:"total"`
	CriadoPor   string     `json:"criado_por"`
	CriadoEm    time.Time  `json:"criado_em"`
	DesfeitoEm  *time.Time `json:"desfeito_em"`
	DesfeitoPor string     `json:"desfeito_por"`
}

type AgruparItemInput struct {
	LancamentoID uuid.UUID `json:"lancamento_id"`
	Valor        string    `json:"valor,omitempty" required:"false" doc:"Valor da linha do banco destinado a este lançamento. Vazio: todo o saldo"`
}

type AgruparLinhaInput struct {
	CodigoGerente string             `json:"codigo_gerente,omitempty" required:"false" writeOnly:"true" doc:"Libera o que excede o seu teto de pagamentos do dia (módulo de permissões ativo)"`
	Itens         []AgruparItemInput `json:"itens" minItems:"2" maxItems:"100"`
	Tolerancia    string             `json:"tolerancia,omitempty" required:"false" doc:"Diferença aceita entre a soma e o valor do banco. Vazio: 0,00. A soma precisa conferir. A diferença é lançada como desconto (o banco pagou menos) ou juros (pagou mais) no maior item"`
	// MP-04
	ConfirmarMaquininha bool `json:"confirmar_cobranca_na_maquininha,omitempty" required:"false" doc:"Dividir mesmo havendo cobrança na maquininha em algum lançamento (sem isso, 409 cobranca-na-maquininha)"`
}

type ItemConciliacao struct {
	LancamentoID uuid.UUID `json:"lancamento_id"`
	BaixaID      uuid.UUID `json:"baixa_id"`
	Numero       int64     `json:"numero"`
	Tipo         string    `json:"tipo" enum:"pagar,receber"`
	Descricao    string    `json:"descricao"`
	EntidadeNome string    `json:"entidade_nome"`
	Valor        string    `json:"valor" doc:"Quanto desta linha do banco foi para o lançamento"`
}

// carregarItens preenche os itens das linhas agrupadas.
func carregarItens(ctx context.Context, tx pgx.Tx, linhas []*ExtratoLinhaBancaria) error {
	var ids []uuid.UUID
	porID := map[uuid.UUID]*ExtratoLinhaBancaria{}
	for _, l := range linhas {
		if l.Agrupada {
			ids = append(ids, l.ID)
			porID[l.ID] = l
			l.Itens = []ItemConciliacao{}
		}
	}
	if len(ids) == 0 {
		return nil
	}
	rows, err := tx.Query(ctx, `SELECT i.linha_id, i.lancamento_id, i.baixa_id, l.numero, l.tipo, l.descricao, coalesce(p.razao_social, p.nome, fu.nome, ''), i.valor
		FROM extrato_linha_itens i JOIN lancamentos l ON l.id = i.lancamento_id
		LEFT JOIN pessoas p ON p.id = l.pessoa_id LEFT JOIN funcionarios fu ON fu.id = l.funcionario_id
		WHERE i.linha_id = ANY($1) ORDER BY i.linha_id, i.ordem`, ids)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var linha uuid.UUID
		var it ItemConciliacao
		var v decimal.Decimal
		if err := rows.Scan(&linha, &it.LancamentoID, &it.BaixaID, &it.Numero, &it.Tipo, &it.Descricao, &it.EntidadeNome, &v); err != nil {
			return err
		}
		it.Valor = num.S2(v)
		porID[linha].Itens = append(porID[linha].Itens, it)
	}
	return rows.Err()
}

// ---------- Lote ----------

func motivoDe(err error) string {
	var e *apperr.Error
	if errors.As(err, &e) {
		if len(e.Fields) > 0 {
			partes := make([]string, 0, len(e.Fields))
			for _, m := range e.Fields {
				partes = append(partes, m)
			}
			sort.Strings(partes)
			return strings.Join(partes, " ")
		}
		return e.Msg
	}
	return "Não foi possível conciliar esta linha."
}

func destinoDe(p *PropostaConciliacao) string {
	switch {
	case p == nil:
		return ""
	case p.cartaoID != uuid.Nil:
		return p.cartaoDestino
	case p.Acao == "criar":
		return "Criar lançamento em " + p.PlanoContaNome
	case p.Candidato != nil:
		tipo := "Pagar"
		if p.Candidato.Tipo == Receber {
			tipo = "Receber"
		}
		d := fmt.Sprintf("%s %d", tipo, p.Candidato.Numero)
		if p.Candidato.EntidadeNome != "" {
			d += " · " + p.Candidato.EntidadeNome
		}
		return d
	}
	return ""
}

// errSimulado interrompe a transação ao fim da simulação: tudo o que foi feito é desfeito.
var errSimulado = errors.New("simulação concluída")

type execLote struct {
	origem  string
	limite  int
	parcial bool
	simular bool
	solicit int
}

// executarLote concilia as linhas alvo (já com Proposta) dentro da transação em curso e devolve o resultado.
// Quem chama decide o que fazer com a transação: o lote é gravado quando Modo == aplicado.
func (s *Service) executarLote(ctx context.Context, tx pgx.Tx, e ExtratoBancario, alvos []*ExtratoLinhaBancaria, x execLote) (ResultadoLote, error) {
	res := ResultadoLote{Modo: "aplicado", Solicitadas: x.solicit, Itens: []ItemLote{}}
	item := func(l *ExtratoLinhaBancaria) ItemLote {
		it := ItemLote{LinhaID: l.ID, Data: l.Data, Descricao: l.Descricao, Valor: l.Valor}
		if p := l.Proposta; p != nil {
			it.Acao, it.Origem, it.Pontos, it.RegraNome, it.Destino = p.Acao, p.Origem, p.Pontos, p.RegraNome, destinoDe(p)
		}
		return it
	}
	// ordem fixa de travas (por id) entre lotes simultâneos; depois as linhas são conciliadas por data
	ids := make([]uuid.UUID, 0, len(alvos))
	for _, l := range alvos {
		ids = append(ids, l.ID)
	}
	if len(ids) > 0 {
		if _, err := tx.Exec(ctx, `SELECT id FROM extrato_linhas WHERE id = ANY($1) ORDER BY id FOR UPDATE`, ids); err != nil {
			return res, err
		}
	}
	// os lançamentos das propostas também são travados em ordem de id: sem isto, dois lotes que propõem os mesmos lançamentos
	// (linhas diferentes, datas em ordem diferente) travariam em círculo. Quem chega depois espera e então vê o lançamento já
	// quitado: a linha vira falha, não um deadlock.
	var lancs []uuid.UUID
	for _, l := range alvos {
		if p := l.Proposta; p != nil && p.Candidato != nil {
			lancs = append(lancs, p.Candidato.LancamentoID)
		}
	}
	if len(lancs) > 0 {
		if _, err := tx.Exec(ctx, `SELECT id FROM lancamentos WHERE id = ANY($1) ORDER BY id FOR UPDATE`, lancs); err != nil {
			return res, err
		}
	}
	var loteID uuid.UUID
	if len(alvos) > 0 {
		loteID = uuid.Must(uuid.NewV7())
		var criador *uuid.UUID
		if a := authctx.Atual(ctx).AtorID(); a != uuid.Nil {
			criador = &a
		}
		var limite *int
		if x.limite > 0 {
			limite = &x.limite
		}
		if _, err := tx.Exec(ctx, `INSERT INTO conciliacao_lotes (id, tenant_id, extrato_id, origem, limite, criado_por, created_by) VALUES ($1, app_tenant(), $2, $3, $4, $5, $6)`,
			loteID, e.ID, x.origem, limite, authctx.Atual(ctx).Nome, criador); err != nil {
			return res, err
		}
	}
	total := decimal.Zero
	for _, l := range alvos {
		it := item(l)
		if l.Proposta == nil {
			it.Situacao, it.Motivo = "falha", "Esta linha não tem proposta: concilie manualmente."
			res.Itens = append(res.Itens, it)
			res.Falhas++
			continue
		}
		// savepoint: a linha que falha não derruba as outras
		err := db.ComSavepoint(ctx, tx, func(sp pgx.Tx) error {
			lt, err := travarLinha(ctx, sp, e.ID, l.ID)
			if err != nil {
				return err
			}
			if err := s.aplicarProposta(ctx, sp, e.ID, lt, l.Proposta); err != nil {
				return err
			}
			_, err = sp.Exec(ctx, `UPDATE extrato_linhas SET lote_id = $2 WHERE id = $1`, l.ID, loteID)
			return err
		})
		if db.FalhaDoSavepoint(err) {
			return res, err
		}
		if err != nil {
			var ae *apperr.Error
			if !errors.As(err, &ae) && ctx.Err() != nil {
				return res, err
			}
			it.Situacao, it.Motivo = "falha", motivoDe(err)
			it.PedeCodigo = ae != nil && ae.Code == apperr.CodigoGerenteExigido
			res.Itens = append(res.Itens, it)
			res.Falhas++
			continue
		}
		it.Situacao = "conciliada"
		res.Itens = append(res.Itens, it)
		res.Conciliadas++
		res.Baixados++
		if l.Proposta.Acao == "criar" {
			res.Criados++
		}
		total = total.Add(l.valor.Abs())
	}
	res.Total = num.S2(total)
	marcar := func(de, para string) {
		for i := range res.Itens {
			if res.Itens[i].Situacao == de {
				res.Itens[i].Situacao = para
			}
		}
	}
	// lote sem nenhuma linha conciliada não fica gravado (a importação segue na mesma transação e dá commit)
	nenhuma := res.Conciliadas == 0
	semLote := func() error {
		if loteID == uuid.Nil || !nenhuma { // com linhas conciliadas o lote só sai com o rollback de quem chama

			return nil
		}
		_, err := tx.Exec(ctx, `DELETE FROM conciliacao_lotes WHERE id = $1`, loteID)
		return err
	}
	switch {
	case x.simular:
		res.Modo = "simulado"
		marcar("conciliada", "simulada")
		return res, nil
	case res.Falhas > 0 && (!x.parcial || res.Conciliadas == 0):
		res.Modo, res.Conciliadas, res.Criados, res.Baixados, res.Total = "revertido", 0, 0, 0, "0.00"
		marcar("conciliada", "revertida")
		return res, semLote()
	case res.Conciliadas == 0:
		return res, semLote() // nada a conciliar
	}
	if _, err := tx.Exec(ctx, `UPDATE conciliacao_lotes SET linhas = $2, criados = $3, baixados = $4, total = $5 WHERE id = $1`, loteID, res.Conciliadas, res.Criados, res.Baixados, total); err != nil {
		return res, err
	}
	res.LoteID = &loteID
	if err := audit.Log(ctx, tx, "extrato", e.ID, "lote_conciliado", map[string]any{"lote": loteID, "origem": x.origem, "linhas": res.Conciliadas, "falhas": res.Falhas, "total": num.S2(total)}); err != nil {
		return res, err
	}
	return res, nil
}

// pendentesComProposta carrega todas as linhas pendentes do extrato, já com a proposta de cada uma.
func (s *Service) pendentesComProposta(ctx context.Context, tx pgx.Tx, e ExtratoBancario) ([]*ExtratoLinhaBancaria, ContaBancaria, error) {
	conta, err := obterConta(ctx, tx, e.ContaID)
	if err != nil {
		return nil, conta, err
	}
	rows, err := tx.Query(ctx, linhaSelect+` WHERE x.extrato_id = $1 AND x.situacao = 'pendente' ORDER BY x.data, x.id`, e.ID)
	if err != nil {
		return nil, conta, err
	}
	lista, err := pgx.CollectRows(rows, lerLinhaExtrato)
	if err != nil {
		return nil, conta, err
	}
	ptrs := make([]*ExtratoLinhaBancaria, len(lista))
	for i := range lista {
		ptrs[i] = &lista[i]
	}
	return ptrs, conta, s.propor(ctx, tx, conta, ptrs)
}

// ConciliarLote aceita as propostas de várias linhas do extrato de uma vez (as escolhidas, ou as de confiança alta).
func (s *Service) ConciliarLote(ctx context.Context, extratoID uuid.UUID, in ConciliarLoteInput) (ResultadoLote, error) {
	if err := exigirExtrato(ctx); err != nil { // financeiro.baixar + ver extrato; a permissão de cada linha vem da ação dela
		return ResultadoLote{}, err
	}
	if len(in.LinhaIDs) == 0 && in.Limite == 0 {
		return ResultadoLote{}, apperr.Invalid(map[string]string{"linha_ids": "Escolha as linhas ou informe o limite de confiança."})
	}
	ctx, err := s.comGerente(ctx, in.CodigoGerente)
	if err != nil {
		return ResultadoLote{}, err
	}
	var res ResultadoLote
	err = s.db.Tx(ctx, func(tx pgx.Tx) error {
		e, err := obterExtrato(ctx, tx, extratoID)
		if err != nil {
			return err
		}
		pend, _, err := s.pendentesComProposta(ctx, tx, e)
		if err != nil {
			return err
		}
		porID := make(map[uuid.UUID]*ExtratoLinhaBancaria, len(pend))
		for _, l := range pend {
			porID[l.ID] = l
		}
		x := execLote{origem: "limite", limite: in.Limite, parcial: in.Parcial, simular: in.Simular}
		var alvos []*ExtratoLinhaBancaria
		var recusadas []ItemLote
		if len(in.LinhaIDs) > 0 {
			x.origem = "selecionadas"
			vistos := map[uuid.UUID]bool{}
			for _, id := range in.LinhaIDs {
				if vistos[id] {
					continue
				}
				vistos[id] = true
				if l := porID[id]; l != nil {
					if in.Limite > 0 && (l.Proposta == nil || l.Proposta.Pontos < in.Limite) {
						continue
					}
					alvos = append(alvos, l)
					continue
				}
				// não está pendente neste extrato: diz o motivo
				var d time.Time
				var v decimal.Decimal
				var desc, sit string
				err := tx.QueryRow(ctx, `SELECT data, valor, descricao, situacao FROM extrato_linhas WHERE id = $1 AND extrato_id = $2`, id, extratoID).Scan(&d, &v, &desc, &sit)
				it := ItemLote{LinhaID: id, Situacao: "falha"}
				switch {
				case err == pgx.ErrNoRows:
					it.Motivo = "Esta linha não pertence a este extrato."
				case err != nil:
					return err
				default:
					it.Data, it.Descricao, it.Valor = d.Format("2006-01-02"), desc, v.StringFixed(2)
					it.Motivo = "Esta linha já foi conciliada."
					if sit == "ignorada" {
						it.Motivo = "Esta linha foi ignorada."
					}
				}
				recusadas = append(recusadas, it)
			}
		} else {
			for _, l := range pend {
				if l.Proposta != nil && l.Proposta.Pontos >= in.Limite {
					alvos = append(alvos, l)
				}
			}
		}
		x.solicit = len(alvos) + len(recusadas)
		sort.SliceStable(alvos, func(a, b int) bool {
			if !alvos[a].data.Equal(alvos[b].data) {
				return alvos[a].data.Before(alvos[b].data)
			}
			return alvos[a].ID.String() < alvos[b].ID.String()
		})
		res, err = s.executarLote(ctx, tx, e, alvos, x)
		if err != nil {
			return err
		}
		if len(recusadas) > 0 { // anexar a uma lista vazia daria nil: o contrato é `itens: []`, nunca null
			res.Itens = append(recusadas, res.Itens...)
		}
		res.Falhas += len(recusadas)
		if len(recusadas) > 0 && !in.Parcial && res.Modo == "aplicado" {
			// linha que nem estava pendente: o lote não vale (já com as outras linhas desfeitas)
			res.Modo, res.Conciliadas, res.Criados, res.Baixados, res.Total, res.LoteID = "revertido", 0, 0, 0, "0.00", nil
			for i := range res.Itens {
				if res.Itens[i].Situacao == "conciliada" {
					res.Itens[i].Situacao = "revertida"
				}
			}
		}
		if res.Modo == "aplicado" {
			return nil
		}
		return errSimulado // nada fica gravado
	})
	if errors.Is(err, errSimulado) {
		err = nil
	}
	return res, err
}

// aplicarRegrasAutomaticas roda na importação: as regras marcadas como automáticas resolvem as linhas novas que casam.
// Segue a transação da importação; a linha que falha fica pendente (sem derrubar a importação). Lançamento a baixar só é
// aplicado sozinho quando há um único candidato.
func (s *Service) aplicarRegrasAutomaticas(ctx context.Context, tx pgx.Tx, extratoID uuid.UUID) (conciliadas, falhas int, err error) {
	var n int
	if err := tx.QueryRow(ctx, `SELECT count(*) FROM conciliacao_regras WHERE ativa AND automatica AND deleted_at IS NULL`).Scan(&n); err != nil || n == 0 {
		return 0, 0, err
	}
	e, err := obterExtrato(ctx, tx, extratoID)
	if err != nil {
		return 0, 0, err
	}
	pend, _, err := s.pendentesComProposta(ctx, tx, e)
	if err != nil {
		return 0, 0, err
	}
	var alvos []*ExtratoLinhaBancaria
	for _, l := range pend {
		if p := l.Proposta; p != nil && p.regra != nil && p.Automatica && p.unica {
			alvos = append(alvos, l)
		}
	}
	if len(alvos) == 0 {
		return 0, 0, nil
	}
	res, err := s.executarLote(ctx, tx, e, alvos, execLote{origem: "importacao", parcial: true, solicit: len(alvos)})
	if err != nil {
		return 0, 0, err
	}
	return res.Conciliadas, res.Falhas, nil
}

// ---------- Lotes: lista e desfazer ----------

func (s *Service) ListarLotes(ctx context.Context, extratoID uuid.UUID) ([]LoteConciliacao, error) {
	if err := perms.Require(ctx, permVerExtrato); err != nil {
		return nil, err
	}
	out := []LoteConciliacao{}
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		if _, err := obterExtrato(ctx, tx, extratoID); err != nil {
			return err
		}
		rows, err := tx.Query(ctx, `SELECT b.id, b.extrato_id, b.origem, b.limite, b.linhas,
				(SELECT count(*) FROM extrato_linhas x WHERE x.lote_id = b.id AND x.situacao = 'conciliada')::int,
				b.criados, b.baixados, b.total, b.criado_por, b.created_at, b.desfeito_em, coalesce(b.desfeito_por, '')
			FROM conciliacao_lotes b WHERE b.extrato_id = $1 AND b.linhas > 0 ORDER BY b.created_at DESC, b.id DESC LIMIT 30`, extratoID)
		if err != nil {
			return err
		}
		out, err = pgx.CollectRows(rows, func(r pgx.CollectableRow) (LoteConciliacao, error) {
			var b LoteConciliacao
			var total decimal.Decimal
			err := r.Scan(&b.ID, &b.ExtratoID, &b.Origem, &b.Limite, &b.Linhas, &b.Restantes, &b.Criados, &b.Baixados, &total, &b.CriadoPor, &b.CriadoEm, &b.DesfeitoEm, &b.DesfeitoPor)
			b.Total = num.S2(total)
			return b, err
		})
		return err
	})
	if out == nil {
		out = []LoteConciliacao{}
	}
	return out, err
}

// DesfazerLote desfaz, numa transação só, todas as linhas que o lote ainda mantém conciliadas: baixas estornadas e
// lançamentos criados pelas linhas cancelados. Se uma linha não puder ser desfeita (por exemplo, período fechado), nada é desfeito.
func (s *Service) DesfazerLote(ctx context.Context, extratoID, loteID uuid.UUID) (ResultadoLote, error) {
	if err := exigirExtrato(ctx); err != nil {
		return ResultadoLote{}, err
	}
	res := ResultadoLote{Modo: "aplicado", Itens: []ItemLote{}, Total: "0.00"}
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		e, err := obterExtrato(ctx, tx, extratoID)
		if err != nil {
			return err
		}
		var desfeito *time.Time
		err = tx.QueryRow(ctx, `SELECT desfeito_em FROM conciliacao_lotes WHERE id = $1 AND extrato_id = $2 FOR UPDATE`, loteID, extratoID).Scan(&desfeito)
		if err == pgx.ErrNoRows {
			return apperr.NotFound("Lote de conciliação")
		}
		if err != nil {
			return err
		}
		if desfeito != nil {
			return apperr.Conflict("Este lote já foi desfeito.")
		}
		rows, err := tx.Query(ctx, `SELECT id FROM extrato_linhas WHERE lote_id = $1 AND situacao = 'conciliada' ORDER BY id FOR UPDATE`, loteID)
		if err != nil {
			return err
		}
		ids, err := pgx.CollectRows(rows, pgx.RowTo[uuid.UUID])
		if err != nil {
			return err
		}
		if len(ids) == 0 {
			return apperr.Conflict("Nenhuma linha deste lote continua conciliada: não há o que desfazer.")
		}
		res.Solicitadas = len(ids)
		total := decimal.Zero
		for _, id := range ids {
			lt, err := travarLinha(ctx, tx, e.ID, id)
			if err != nil {
				return err
			}
			it := ItemLote{LinhaID: id, Data: lt.Data, Descricao: lt.Descricao, Valor: lt.Valor}
			err = db.ComSavepoint(ctx, tx, func(sp pgx.Tx) error { return desfazerLinhaTx(ctx, sp, e.ID, lt) })
			if db.FalhaDoSavepoint(err) {
				return err
			}
			if err != nil {
				var ae *apperr.Error
				if !errors.As(err, &ae) && ctx.Err() != nil {
					return err
				}
				it.Situacao, it.Motivo = "falha", motivoDe(err)
				res.Itens = append(res.Itens, it)
				res.Falhas++
				continue
			}
			it.Situacao = "desfeita"
			res.Itens = append(res.Itens, it)
			res.Conciliadas++
			total = total.Add(lt.valor.Abs())
		}
		res.Total = num.S2(total)
		if res.Falhas > 0 {
			res.Modo, res.Conciliadas = "revertido", 0
			for i := range res.Itens {
				if res.Itens[i].Situacao == "desfeita" {
					res.Itens[i].Situacao = "revertida"
				}
			}
			return errSimulado
		}
		if _, err := tx.Exec(ctx, `UPDATE conciliacao_lotes SET desfeito_em = now(), desfeito_por = $2 WHERE id = $1`, loteID, authctx.Atual(ctx).Nome); err != nil {
			return err
		}
		res.LoteID = &loteID
		return audit.Log(ctx, tx, "extrato", e.ID, "lote_desfeito", map[string]any{"lote": loteID, "linhas": res.Conciliadas})
	})
	if errors.Is(err, errSimulado) {
		err = nil
	}
	return res, err
}

// ---------- Linha dividida em vários lançamentos ----------

// AgruparLinha concilia uma linha do banco com vários lançamentos em aberto (a maquininha liquida 8 vendas num crédito):
// cada lançamento recebe a sua baixa, com a data do banco e a conta do extrato, e a soma precisa fechar com o valor da linha
// (ou ficar dentro da tolerância). O inverso, vários créditos para um lançamento só, já funciona com baixas parciais, uma por linha.
func (s *Service) AgruparLinha(ctx context.Context, extratoID, linhaID uuid.UUID, in AgruparLinhaInput) (ExtratoLinhaBancaria, error) {
	ctx, err := s.comGerente(ctx, in.CodigoGerente)
	if err != nil {
		return ExtratoLinhaBancaria{}, err
	}
	var out ExtratoLinhaBancaria
	err = s.db.Tx(ctx, func(tx pgx.Tx) error {
		l, err := travarLinha(ctx, tx, extratoID, linhaID)
		if err != nil {
			return err
		}
		if err := exigir(ctx, l.tipo(), "baixar"); err != nil {
			return err
		}
		if err := jaResolvida(l); err != nil {
			return err
		}
		f := apperr.Fields{}
		tol := num.Moeda(f, "tolerancia", in.Tolerancia)
		if tol.IsNegative() {
			f.Add("tolerancia", "A tolerância não pode ser negativa.")
		}
		if err := f.Err(); err != nil {
			return err
		}
		type parte struct {
			x     linha
			valor decimal.Decimal
		}
		ordenados := make([]int, len(in.Itens))
		for i := range ordenados {
			ordenados[i] = i
		}
		sort.Slice(ordenados, func(a, b int) bool {
			return in.Itens[ordenados[a]].LancamentoID.String() < in.Itens[ordenados[b]].LancamentoID.String()
		})
		partes := make([]parte, len(in.Itens))
		vistos := map[uuid.UUID]bool{}
		soma := decimal.Zero
		for _, i := range ordenados { // trava na ordem dos ids: lotes simultâneos não se travam em círculo
			it := in.Itens[i]
			if vistos[it.LancamentoID] {
				return apperr.Invalid(map[string]string{"itens": "Há um lançamento repetido na divisão."})
			}
			vistos[it.LancamentoID] = true
			x, err := carregar(ctx, tx, "", it.LancamentoID, true)
			if err != nil {
				return err
			}
			switch {
			case x.Tipo != l.tipo():
				return apperr.Invalid(map[string]string{"itens": "Uma entrada do banco concilia com contas a receber; uma saída, com contas a pagar."})
			case x.TransfID != nil:
				return apperr.Conflict(fmt.Sprintf("O lançamento %d é de uma transferência entre contas e é criado já quitado.", x.Numero))
			case x.CanceladoEm != nil:
				return apperr.Conflict(fmt.Sprintf("O lançamento %d está cancelado.", x.Numero))
			case x.saldo().Sign() <= 0:
				return apperr.Conflict(fmt.Sprintf("O lançamento %d já está quitado.", x.Numero))
			}
			v := x.saldo()
			if strings.TrimSpace(it.Valor) != "" {
				ff := apperr.Fields{}
				v = num.Moeda(ff, "itens", it.Valor)
				if err := ff.Err(); err != nil {
					return err
				}
				if !v.IsPositive() || v.GreaterThan(x.saldo()) {
					return apperr.Invalid(map[string]string{"itens": fmt.Sprintf("O valor do lançamento %d precisa ser maior que zero e não exceder o saldo em aberto (%s).", x.Numero, br.Reais(x.saldo()))})
				}
			}
			partes[i] = parte{x, v}
			soma = soma.Add(v)
		}
		alvo := l.valor.Abs()
		diff := soma.Sub(alvo) // > 0: o banco movimentou menos que a soma dos lançamentos
		if diff.Abs().GreaterThan(tol) {
			msg := fmt.Sprintf("A soma não confere. Os lançamentos escolhidos somam %s e a linha do banco mostra %s (diferença de %s", br.Reais(soma), br.Reais(alvo), br.Reais(diff.Abs()))
			if tol.IsPositive() {
				msg += fmt.Sprintf(", acima da tolerância de %s)", br.Reais(tol))
			} else {
				msg += ")"
			}
			return apperr.Invalid(map[string]string{"itens": msg + "."})
		}
		hospedeiro := 0 // o maior item recebe a diferença (desconto ou juros)
		for i, p := range partes {
			if p.valor.GreaterThan(partes[hospedeiro].valor) {
				hospedeiro = i
			}
		}
		if diff.IsPositive() && diff.GreaterThanOrEqual(partes[hospedeiro].valor) {
			return apperr.Invalid(map[string]string{"itens": "A diferença é maior que o maior lançamento: confira a seleção."})
		}
		conta := l.contaID
		obs := "Conciliação bancária (linha dividida): " + l.Descricao
		if r := []rune(obs); len(r) > 500 {
			obs = string(r[:500])
		}
		type feito struct {
			lanc, baixa uuid.UUID
			valor       decimal.Decimal
			numero      int64
		}
		var feitos []feito
		for i, p := range partes { // baixa na ordem pedida; a primeira fica na linha como lançamento principal
			vb := valoresBaixa{data: l.data, valor: p.valor, conta: &conta, obs: obs}
			efeito := p.valor
			if i == hospedeiro && !diff.IsZero() {
				if diff.IsPositive() {
					vb.desconto, efeito = diff, p.valor.Sub(diff)
				} else {
					vb.juros, efeito = diff.Neg(), p.valor.Add(diff.Neg())
				}
			}
			if err := confirmarBaixaNaMaquininha(ctx, tx, p.x.ID, in.ConfirmarMaquininha); err != nil {
				return err
			}
			if _, err := registrarBaixa(ctx, tx, p.x, vb); err != nil {
				return err
			}
			baixa, err := baixaAtiva(ctx, tx, p.x.ID)
			if err != nil {
				return err
			}
			feitos = append(feitos, feito{p.x.ID, baixa, efeito, p.x.Numero})
		}
		for i, ft := range feitos {
			if _, err := tx.Exec(ctx, `INSERT INTO extrato_linha_itens (id, tenant_id, linha_id, lancamento_id, baixa_id, valor, ordem) VALUES ($1, app_tenant(), $2, $3, $4, $5, $6)`,
				uuid.Must(uuid.NewV7()), l.ID, ft.lanc, ft.baixa, ft.valor, i); err != nil {
				return err
			}
			if err := audit.Log(ctx, tx, "lancamento", ft.lanc, "conciliado", map[string]any{"extrato": extratoID, "linha": l.ID, "linha_dividida": true}); err != nil {
				return err
			}
		}
		if err := marcarConciliada(ctx, tx, l, feitos[0].lanc, &feitos[0].baixa, true, false, "divisao", nil); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `UPDATE extrato_linhas SET agrupada = true WHERE id = $1`, l.ID); err != nil {
			return err
		}
		if err := audit.Log(ctx, tx, "extrato", extratoID, "linha_dividida", map[string]any{"linha": l.ID, "lancamentos": len(feitos), "valor": num.S2(alvo)}); err != nil {
			return err
		}
		out, err = relida(ctx, tx, l.ID)
		return err
	})
	return out, err
}

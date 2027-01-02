package financeiro

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/shopspring/decimal"

	"nitrous/api/internal/aprovacao"
	"nitrous/api/internal/cadastros"
	"nitrous/api/internal/platform/acesso"
	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/audit"
	"nitrous/api/internal/platform/authctx"
	"nitrous/api/internal/platform/br"
	"nitrous/api/internal/platform/eventos"
	"nitrous/api/internal/platform/num"
	"nitrous/api/internal/platform/perms"
)

// Integrações: venda e compra lançam e estornam os próprios lançamentos na MESMA transação do documento.
// O service de vendas e o de compras chamam estas funções (com o tx deles); nada aqui confere permissão de Financeiro,
// porque quem vende ou compra não precisa ser quem baixa.

// ParcelaOrigem é uma parcela de venda ou de compra que vira um lançamento.
type ParcelaOrigem struct {
	Vencimento time.Time
	Valor      decimal.Decimal
	FormaID    *uuid.UUID // a forma escolhida (venda); vazio usa Modalidade ou a primeira disponível
	Modalidade string     // compra: a modalidade da forma de pagamento (tipo), quando a parcela só guarda o texto
	Observacao string
	// OE-11: desconto por antecipação da condição de pagamento. Zero/vazio = a parcela não tem; o lançamento guarda o percentual e o
	// último dia (a baixa sugere o desconto, sem lançar nada sozinho).
	DescontoPct decimal.Decimal
	DescontoAte time.Time
	// Plano de contas escolhido nesta parcela (venda). Vazio = o do documento ou o de fábrica.
	PlanoContaID *uuid.UUID
	// TrocouPlano: esta edição mudou o plano da parcela, então o lançamento é refeito com o novo. Sem isto, um lançamento
	// reclassificado no financeiro não é refeito só por ter outra conta.
	TrocouPlano bool
}

// DescontoAntecipacaoDe lê o desconto por antecipação que a parcela de venda ou de compra guarda como texto (percentual e último
// dia): só vale quando os dois vêm; sem um deles, zero (a parcela não tem desconto). Texto inválido vira zero, como sempre foi.
func DescontoAntecipacaoDe(pct, ate *string) (decimal.Decimal, time.Time) {
	if pct == nil || ate == nil {
		return decimal.Zero, time.Time{}
	}
	return num.DecOuZero(*pct), br.DataISOOu(*ate, time.Time{})
}

// Origem descreve o documento que gera os lançamentos.
type Origem struct {
	Tipo          string // Pagar ou Receber
	Origem        string // "venda", "compra", "nota" (nota fiscal avulsa) ou "nfse_recebida" (NFS-e de serviço contratado)
	ID            uuid.UUID
	LojaID        uuid.UUID
	Rotulo        string // "Venda nº 12": vira a descrição do lançamento
	PessoaID      *uuid.UUID
	Data          time.Time // competência
	CentroCustoID *uuid.UUID
	NFe           string
	NFSe          string // número da NFS-e (nfse_recebida)
	Parcelas      []ParcelaOrigem
	// Escolhas do usuário que a origem respeita no lugar dos padrões (nfse_recebida): o plano de contas, a conta bancária e a forma.
	// Vazio = o padrão da origem. Quando informadas, são conferidas (ativas e disponíveis na loja do documento).
	PlanoContaID    *uuid.UUID
	ContaBancariaID *uuid.UUID
}

// planoDaOrigem: a conta de fábrica do plano em que cada origem lança.
func planoDaOrigem(o Origem) string {
	switch {
	case o.Origem == "compra" || o.Tipo == Pagar:
		return "1.2.2" // Compras (a nota fiscal de entrada também)
	}
	return "2.1.1" // Vendas de produtos
}

// modalidadeDoTexto liga o texto da parcela da compra à modalidade (tipo) da forma de pagamento.
func modalidadeDoTexto(t string) string {
	switch t {
	case "cartao":
		return "cartao_credito"
	case "outra":
		return "outro"
	}
	return t
}

type formaInfo struct {
	id           uuid.UUID
	tipo         string
	confirmacao  string
	contaForma   *uuid.UUID
	disponivelEm string
}

// formaDaParcela acha a forma da parcela: a escolhida, a da modalidade ou a primeira ativa que serve ao tipo.
func formaDaParcela(ctx context.Context, tx pgx.Tx, tipo string, p ParcelaOrigem) (formaInfo, error) {
	var f formaInfo
	const cols = `SELECT id, tipo, confirmacao_automatica, conta_bancaria_id, disponivel_em FROM formas_pagamento`
	var err error
	if p.FormaID != nil {
		err = tx.QueryRow(ctx, cols+` WHERE id = $1`, *p.FormaID).Scan(&f.id, &f.tipo, &f.confirmacao, &f.contaForma, &f.disponivelEm)
		return f, err
	}
	if p.Modalidade != "" {
		err = tx.QueryRow(ctx, cols+` WHERE tipo = $1 AND ativo AND disponivel_em IN ('pagar_receber', $2) ORDER BY ordem LIMIT 1`, modalidadeDoTexto(p.Modalidade), tipo).
			Scan(&f.id, &f.tipo, &f.confirmacao, &f.contaForma, &f.disponivelEm)
		if err != pgx.ErrNoRows {
			return f, err
		}
	}
	err = tx.QueryRow(ctx, cols+` WHERE ativo AND disponivel_em IN ('pagar_receber', $1) ORDER BY ordem LIMIT 1`, tipo).Scan(&f.id, &f.tipo, &f.confirmacao, &f.contaForma, &f.disponivelEm)
	if err == pgx.ErrNoRows {
		return f, apperr.InvalidMsg("Cadastre uma forma de pagamento ativa para " + nomeTipo(tipo) + " em Financeiro › Contas, plano e categorias.")
	}
	return f, err
}

// contaDaForma: a conta bancária da forma de pagamento; sem ela, a primeira conta ativa da loja (ou qualquer conta ativa).
func contaDaForma(ctx context.Context, tx pgx.Tx, f formaInfo, loja uuid.UUID) (uuid.UUID, error) {
	if f.contaForma != nil {
		return *f.contaForma, nil
	}
	var id uuid.UUID
	err := tx.QueryRow(ctx, `SELECT c.id FROM contas_bancarias c WHERE c.ativo
		ORDER BY EXISTS (SELECT 1 FROM conta_bancaria_lojas cl WHERE cl.conta_id = c.id AND cl.loja_id = $1) DESC, c.created_at, c.nome LIMIT 1`, loja).Scan(&id)
	if err == pgx.ErrNoRows {
		return id, apperr.InvalidMsg("Cadastre uma conta bancária ativa em Financeiro › Contas, plano e categorias.")
	}
	return id, err
}

// conferirEscolhas confere o plano, a conta e a forma que o usuário escolheu para uma origem: ativos, do tipo certo e disponíveis na loja.
func conferirEscolhas(ctx context.Context, tx pgx.Tx, o Origem, forma uuid.UUID) error {
	f := apperr.Fields{}
	if o.PlanoContaID != nil {
		if err := ConferirPlanoDaOrigem(ctx, tx, f, "plano_conta_id", o.Tipo, *o.PlanoContaID); err != nil {
			return err
		}
	}
	if o.ContaBancariaID != nil {
		var ok bool
		if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM contas_bancarias c WHERE c.id = $1 AND c.ativo AND EXISTS (SELECT 1 FROM conta_bancaria_lojas cl WHERE cl.conta_id = c.id AND cl.loja_id = $2))`, *o.ContaBancariaID, o.LojaID).Scan(&ok); err != nil {
			return err
		}
		if !ok {
			f.Add("conta_bancaria_id", "A conta bancária precisa estar ativa e disponível na loja do documento.")
		}
	}
	if forma != uuid.Nil {
		var ok bool
		if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM formas_pagamento WHERE id = $1 AND ativo AND disponivel_em IN ('pagar_receber', $2))`, forma, o.Tipo).Scan(&ok); err != nil {
			return err
		}
		if !ok {
			f.Add("forma_pagamento_id", "Escolha uma forma de pagamento ativa para "+nomeTipo(o.Tipo)+".")
		}
	}
	return f.Err()
}

// ConferirPlanoDaOrigem confere a conta do plano escolhida num documento: do último nível, ativa e do sentido certo (RLS: só a da empresa).
func ConferirPlanoDaOrigem(ctx context.Context, tx pgx.Tx, f apperr.Fields, campo, tipo string, id uuid.UUID) error {
	var ok bool
	if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM plano_contas WHERE id = $1 AND ativo AND nivel = 3 AND movimentacao = $2)`, id, movimentacao(tipo)).Scan(&ok); err != nil {
		return err
	}
	if !ok {
		f.Add(campo, "Escolha uma conta do plano de contas, ativa e de "+movimentacao(tipo)+".")
	}
	return nil
}

// quitaNoAto: a parcela já nasce confirmada quando a forma confirma sozinha.
func quitaNoAto(o Origem, f formaInfo, venc time.Time) bool {
	// O vale-compra é crédito que o cliente já tinha: a parcela paga com ele nunca fica em aberto.
	if f.tipo == "vale" && o.Tipo == Receber {
		return true
	}
	if venc.After(br.HojeData()) {
		return false
	}
	return f.confirmacao == "sempre"
}

type lancExistente struct {
	id             uuid.UUID
	numero         int64
	vencimento     time.Time
	valor          decimal.Decimal
	forma          uuid.UUID
	pessoa, centro *uuid.UUID
	manual         decimal.Decimal // baixas ativas feitas por uma pessoa
	competencia    time.Time       // OE-01: o fechamento do financeiro confere a competência; zero = não confere
	descPct        decimal.Decimal // OE-11
	descAte        *time.Time
	plano          uuid.UUID
}

// ehDocumento: lançamentos que pertencem a outro documento (venda, compra, devolução ou nota fiscal) e só mudam por ele.
func ehDocumento(origem string) bool {
	return origem == "venda" || origem == "compra" || origem == "devolucao" || origem == "devolucao_compra" || origem == "nota" || origem == OrigemAdiantamento || origem == "nfse_recebida" || origem == origemFatura
}

// nomeDocumento é o texto das mensagens: "vem de uma venda", "vem de uma nota fiscal".
func nomeDocumento(origem string) string {
	if origem == "devolucao" {
		return "devolução"
	}
	if origem == "devolucao_compra" {
		return "devolução ao fornecedor"
	}
	if origem == origemFatura {
		return "fatura de cartão"
	}
	if origem == "nota" {
		return "nota fiscal"
	}
	if origem == OrigemAdiantamento {
		return "operação de adiantamento (fornecedor ou cliente)"
	}
	if origem == "nfse_recebida" {
		return "NFS-e recebida"
	}
	return origem
}

// ResumoOrigem diz se o documento já lançou no financeiro: o tipo dos lançamentos (pagar ou receber, vazio se não há) e quantos são.
func ResumoOrigem(ctx context.Context, tx pgx.Tx, origem string, id uuid.UUID) (tipo string, n int, err error) {
	rows, err := tx.Query(ctx, `SELECT tipo FROM lancamentos WHERE origem = $1 AND origem_id = $2 AND deleted_at IS NULL`, origem, id)
	if err != nil {
		return "", 0, err
	}
	tipos, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil || len(tipos) == 0 {
		return "", 0, err
	}
	return tipos[0], len(tipos), nil
}

// TransferirOrigem passa as contas de um documento para o que o substituiu (a NF-e do servidor reserva no lugar da tentativa
// normal), sem mexer em valores nem em baixas.
func TransferirOrigem(ctx context.Context, tx pgx.Tx, origem string, de, para uuid.UUID) (int64, error) {
	tag, err := tx.Exec(ctx, `UPDATE lancamentos SET origem_id = $3, updated_at = now() WHERE origem = $1 AND origem_id = $2 AND deleted_at IS NULL`, origem, de, para)
	return tag.RowsAffected(), err
}

func lancamentosDaOrigem(ctx context.Context, tx pgx.Tx, origem string, id uuid.UUID) ([]lancExistente, error) {
	// A baixa manual também trava o lançamento. Só leia as baixas em outra
	// instrução, com um snapshot que já enxergue quem confirmou enquanto esperávamos.
	if _, err := tx.Exec(ctx, `SELECT id FROM lancamentos WHERE origem = $1 AND origem_id = $2 AND deleted_at IS NULL ORDER BY parcela, numero FOR UPDATE`, origem, id); err != nil {
		return nil, err
	}
	rows, err := tx.Query(ctx, `SELECT l.id, l.numero, l.vencimento, l.valor, l.forma_pagamento_id, l.pessoa_id, l.centro_custo_id,
			coalesce((SELECT sum(b.valor) FROM lancamento_baixas b WHERE b.lancamento_id = l.id AND b.estornada_em IS NULL AND NOT b.automatica), 0), l.competencia,
			coalesce(l.desconto_antecip_pct, 0), l.desconto_antecip_ate, l.plano_conta_id
		FROM lancamentos l WHERE l.origem = $1 AND l.origem_id = $2 AND l.deleted_at IS NULL ORDER BY l.parcela, l.numero`, origem, id)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (lancExistente, error) {
		var e lancExistente
		err := r.Scan(&e.id, &e.numero, &e.vencimento, &e.valor, &e.forma, &e.pessoa, &e.centro, &e.manual, &e.competencia, &e.descPct, &e.descAte, &e.plano)
		return e, err
	})
}

// removerLancamentos tira os lançamentos de uma origem. Baixa feita por uma pessoa bloqueia; a automática é estornada junto.
func removerLancamentos(ctx context.Context, tx pgx.Tx, rotulo string, ls []lancExistente) error {
	for _, e := range ls { // OE-01: nada some de um período fechado do financeiro (nem pela automação de situação)
		if err := conferirFechamento(ctx, tx, e.competencia); err != nil {
			return err
		}
		if err := conferirBaixas(ctx, tx, e.id, nil); err != nil { // as baixas automáticas que serão estornadas também
			return err
		}
	}
	for _, e := range ls {
		if e.manual.IsPositive() {
			return apperr.Conflict(fmt.Sprintf("%s tem o lançamento nº %d já baixado no financeiro (%s). Cancele a confirmação no Financeiro antes de alterar a situação, editar ou excluir.",
				rotulo, e.numero, br.Reais(e.manual)))
		}
	}
	for _, e := range ls { // MP-04: conta cobrada na maquininha ou por link não some (nem é recriada)
		if err := cobrancaOnlineImpede(ctx, tx, e.id, "alterar a situação, editar ou excluir "+strings.ToLower(rotulo)); err != nil {
			return err
		}
	}
	for _, e := range ls {
		if err := estornarBaixasDoLancamento(ctx, tx, e.id); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `UPDATE lancamentos SET deleted_at = now(), updated_at = now() WHERE id = $1`, e.id); err != nil {
			return err
		}
		if err := audit.Log(ctx, tx, "lancamento", e.id, "excluido", map[string]any{"numero": e.numero, "motivo": rotulo}); err != nil {
			return err
		}
	}
	return nil
}

// SincronizarOrigem faz o financeiro refletir o documento: com deve=true há um lançamento por parcela; com deve=false não há nenhum.
// Só mexe quando algo mudou (parcelas, forma, cliente, centro), como o estoque faz em lancarEstoque.
// Numa venda a receber, confere o limite de crédito do cliente: barra, ou só avisa (o texto volta em aviso) quando o cliente pode exceder.
func SincronizarOrigem(ctx context.Context, tx pgx.Tx, o Origem, deve bool) (aviso string, err error) {
	existentes, err := lancamentosDaOrigem(ctx, tx, o.Origem, o.ID)
	if err != nil {
		return "", err
	}
	if !deve {
		return "", removerLancamentos(ctx, tx, o.Rotulo, existentes)
	}
	type desejada struct {
		p     ParcelaOrigem
		forma formaInfo
	}
	var queremos []desejada
	for _, p := range o.Parcelas {
		if !p.Valor.IsPositive() {
			continue
		}
		if p.FormaID != nil && (o.PlanoContaID != nil || o.ContaBancariaID != nil) {
			if err := conferirEscolhas(ctx, tx, o, *p.FormaID); err != nil {
				return "", err
			}
		}
		f, err := formaDaParcela(ctx, tx, o.Tipo, p)
		if err != nil {
			return "", err
		}
		queremos = append(queremos, desejada{p, f})
	}
	// o plano de cada lançamento: o da parcela, o do documento ou o de fábrica (lido só quando precisa)
	var padrao uuid.UUID
	planoDe := func(p ParcelaOrigem) (uuid.UUID, error) {
		switch {
		case p.PlanoContaID != nil:
			return *p.PlanoContaID, nil
		case o.PlanoContaID != nil:
			return *o.PlanoContaID, nil
		case padrao == uuid.Nil:
			var err error
			if padrao, err = planoPadrao(ctx, tx, planoDaOrigem(o)); err != nil {
				return uuid.Nil, err
			}
		}
		return padrao, nil
	}
	igual := len(existentes) == len(queremos)
	for i := 0; igual && i < len(queremos); i++ {
		e, q := existentes[i], queremos[i]
		igual = e.vencimento.Equal(q.p.Vencimento) && e.valor.Equal(q.p.Valor) && e.forma == q.forma.id &&
			num.IgualPtr(e.pessoa, o.PessoaID) && num.IgualPtr(e.centro, o.CentroCustoID) && e.descPct.Equal(q.p.DescontoPct) && mesmoDia(e.descAte, q.p.DescontoAte)
		if igual && q.p.TrocouPlano {
			plano, err := planoDe(q.p)
			if err != nil {
				return "", err
			}
			igual = e.plano == plano
		}
	}
	if igual {
		return "", nil
	}
	if err := removerLancamentos(ctx, tx, o.Rotulo, existentes); err != nil {
		return "", err
	}
	if len(queremos) == 0 {
		return "", nil
	}
	if o.Tipo == Receber && o.PessoaID != nil {
		aberto := decimal.Zero
		for _, q := range queremos {
			if !quitaNoAto(o, q.forma, q.p.Vencimento) {
				aberto = aberto.Add(q.p.Valor)
			}
		}
		if aviso, err = conferirLimite(ctx, tx, o, aberto); err != nil {
			return "", err
		}
	}
	if err := conferirFechamento(ctx, tx, o.Data); err != nil { // OE-01: nem nasce lançamento em período fechado
		return "", err
	}
	sit, err := situacaoPendente(ctx, tx)
	if err != nil {
		return "", err
	}
	var grupo *uuid.UUID
	if len(queremos) > 1 {
		g := uuid.Must(uuid.NewV7())
		grupo = &g
	}
	origemID := o.ID
	for i, q := range queremos {
		var conta uuid.UUID
		if o.ContaBancariaID != nil {
			conta = *o.ContaBancariaID
		} else if conta, err = contaDaForma(ctx, tx, q.forma, o.LojaID); err != nil {
			return "", err
		}
		plano, err := planoDe(q.p)
		if err != nil {
			return "", err
		}
		d := dados{descricao: o.Rotulo, competencia: o.Data, vencimento: q.p.Vencimento, valor: q.p.Valor, pessoaID: o.PessoaID, plano: plano, centro: o.CentroCustoID,
			forma: q.forma.id, conta: conta, obs: num.Nz(q.p.Observacao), nfe: num.Nz(o.NFe), nfse: num.Nz(o.NFSe)}
		id, numero, err := inserir(ctx, tx, novoLancamento{tipo: o.Tipo, loja: o.LojaID, d: d, valor: q.p.Valor, vencimento: q.p.Vencimento, parcela: i + 1, parcelas: len(queremos),
			grupo: grupo, origem: o.Origem, origemID: &origemID, situacao: sit, descAntecipPct: q.p.DescontoPct, descAntecipAte: q.p.DescontoAte})
		if err != nil {
			return "", err
		}
		if err := audit.Log(ctx, tx, "lancamento", id, "criado", map[string]any{"numero": numero, "origem": o.Origem, "documento": o.Rotulo, "valor": num.S2(q.p.Valor),
			"parcela": fmt.Sprintf("%d/%d", i+1, len(queremos))}); err != nil {
			return "", err
		}
		if quitaNoAto(o, q.forma, q.p.Vencimento) {
			// OE-19: a baixa automática de uma conta a pagar também passa pela alçada de pagamento. Vale a aprovação do pagamento ou,
			// numa compra, a da própria compra (aprovada e gasta neste lançamento) para esse valor: quem aprovou a compra já viu o pagamento.
			if o.Tipo == Pagar {
				c := aprovacao.Consulta{Tipo: aprovacao.Pagamento, Loja: o.LojaID, AlvoID: id, Valor: q.p.Valor, Base: q.p.Valor, Consome: true}
				if grupo != nil {
					c.Base = decimal.Zero
					for _, r := range queremos {
						c.Base = c.Base.Add(r.p.Valor)
					}
				}
				if o.Origem == "compra" {
					c.CompraOrigem = &origemID
				}
				if err := aprovacao.Exigir(ctx, tx, c); err != nil {
					return "", err
				}
			}
			if err := baixarAutomatico(ctx, tx, id, q.p.Valor, q.forma.id, conta, br.HojeData(), "Confirmado automaticamente"); err != nil {
				return "", err
			}
		}
	}
	return aviso, nil
}

// SaiNoAto é quanto lançar o documento pagaria na hora: a mesma regra de quitaNoAto que SincronizarOrigem aplica a cada parcela.
func SaiNoAto(ctx context.Context, tx pgx.Tx, o Origem) (decimal.Decimal, error) {
	total := decimal.Zero
	for _, p := range o.Parcelas {
		f, err := formaDaParcela(ctx, tx, o.Tipo, p)
		if err != nil {
			return decimal.Zero, err
		}
		if quitaNoAto(o, f, p.Vencimento) {
			total = total.Add(p.Valor)
		}
	}
	return total, nil
}

// conferirLimite barra a venda que estoura o limite de crédito do cliente, ou só avisa quando ele pode exceder.
// CRED-02: numa rede (matriz e filiais) a trava é a da matriz, para as filiais passarem uma de cada vez pelo mesmo limite.
// Trava o cliente até o commit numa instrução própria: duas vendas simultâneas do mesmo cliente passam uma de cada vez,
// e a leitura do saldo (outra instrução, outro snapshot) já enxerga o que a primeira lançou.
func conferirLimite(ctx context.Context, tx pgx.Tx, o Origem, aberto decimal.Decimal) (string, error) {
	if !aberto.IsPositive() {
		return "", nil
	}
	if _, err := tx.Exec(ctx, `SELECT 1 FROM pessoas WHERE id = (SELECT coalesce(matriz_id, id) FROM pessoas WHERE id = $1) FOR NO KEY UPDATE`, *o.PessoaID); err != nil {
		return "", err
	}
	c, err := cadastros.CreditoDoCliente(ctx, tx, *o.PessoaID, &o.ID)
	if err != nil {
		return "", err
	}
	if o.Origem == "venda" {
		lim, err := acesso.LimitesVenda(ctx, tx, o.LojaID, []string{"credito.dias_atraso_max", "credito.venda_prazo_sem_limite", "credito.exceder_limite_valor"})
		if err != nil {
			return "", err
		}
		if err := conferirPrazo(ctx, tx, o, lim, c); err != nil {
			return "", err
		}
		if n, ok := lim.Numero("credito.exceder_limite_valor"); ok && c.LimiteCadastrado != nil {
			c.Limite = c.LimiteCadastrado
			excesso := c.EmUso.Add(c.Comprometido).Add(aberto).Sub(*c.Limite)
			if excesso.IsPositive() {
				switch n.Classificar(excesso) {
				case acesso.FaixaNegado:
					return "", apperr.Conflict("A venda ultrapassa o teto de crédito permitido.")
				case acesso.FaixaLivre:
					c.PermiteExceder = true
				default:
					c.PermiteExceder = false
				}
			}
		}
	}
	if c.Limite == nil {
		return "", err
	}
	// OE-06: o que já deve + o que está aprovado e ainda não lançou financeiro + esta venda.
	if c.EmUso.Add(c.Comprometido).Add(aberto).LessThanOrEqual(*c.Limite) {
		return "", nil
	}
	// A dívida é o total da empresa: quando parte dela está numa loja que o usuário não vê, a mensagem sai sem o valor devido,
	// para não vazar outra loja. Se toda a dívida está nas lojas dele, o valor aparece como para o administrador.
	lojas, restrito, err := perms.Restrito(ctx, tx)
	if err != nil {
		return "", err
	}
	if restrito {
		visivel, err := cadastros.CreditoDoClienteVisto(ctx, tx, *o.PessoaID, &o.ID, lojas, restrito)
		if err != nil {
			return "", err
		}
		restrito = !visivel.EmUso.Equal(c.EmUso) || !visivel.Comprometido.Equal(c.Comprometido)
	}
	sujeito, deve := "O cliente", "saldo devedor de"
	if c.Rede != nil { // CRED-02: o que pesa é a dívida da rede inteira
		sujeito = "A rede " + c.Rede.MatrizNome
		if c.Rede.MatrizNome == "" {
			sujeito = "A rede do cliente"
		}
	}
	msg := fmt.Sprintf("%s excede o limite de crédito (%s): %s %s e esta venda soma %s a receber.", sujeito, br.Reais(*c.Limite), deve, br.Reais(c.EmUso), br.Reais(aberto))
	if c.Comprometido.IsPositive() {
		msg = fmt.Sprintf("%s excede o limite de crédito (%s): %s %s, há %s em vendas aprovadas ainda sem financeiro e esta venda soma %s a receber.",
			sujeito, br.Reais(*c.Limite), deve, br.Reais(c.EmUso), br.Reais(c.Comprometido), br.Reais(aberto))
	}
	if restrito {
		msg = fmt.Sprintf("%s excede o limite de crédito (%s): esta venda soma %s a receber.", sujeito, br.Reais(*c.Limite), br.Reais(aberto))
	}
	if acesso.Restrito(ctx, acesso.ClasseCredito) { // PERM-17: sem os valores
		msg = sujeito + " excede o limite de crédito."
	}
	if l, ok := ctx.Value(chaveLiberacao{}).(liberacaoLimite); ok { // OE-06: liberação pontual do gerente, com registro
		if err := audit.Log(ctx, tx, "pedido", o.ID, "limite_liberado", map[string]any{"limite": num.S2(*c.Limite), "em_uso": num.S2(c.EmUso),
			"comprometido": num.S2(c.Comprometido), "esta_venda": num.S2(aberto), "liberado_por": l.gerente, "documento": o.Rotulo}); err != nil {
			return "", err
		}
		if l.registrar != nil { // GER-01: a trilha «quem liberou» (o histórico já tem o limite_liberado acima)
			if err := l.registrar(ctx, tx, o.ID, num.S2(*c.Limite)); err != nil {
				return "", err
			}
		}
		return "", avisarCreditoEstourado(ctx, tx, o, *c.Limite, aberto, l.gerente)
	}
	if !c.PermiteExceder {
		return "", apperr.ConflictCode(apperr.CodigoLimiteCredito, msg+" Receba as contas em aberto, reduza a venda, libere o limite no cadastro do cliente ou informe o código de gerente.")
	}
	return msg, avisarCreditoEstourado(ctx, tx, o, *c.Limite, aberto, "")
}

// avisarCreditoEstourado (NOT-02) publica «cliente.credito_estourado» quando uma venda passa do limite e mesmo assim sai (cliente que
// pode exceder ou liberação do gerente). Uma vez por venda: a marca impede repetir quando o financeiro da venda é refeito.
// A carga não leva o que o cliente já deve (é o total da empresa, que quem vê só algumas lojas não pode ler).
func avisarCreditoEstourado(ctx context.Context, tx pgx.Tx, o Origem, limite, aberto decimal.Decimal, liberadoPor string) error {
	if o.Origem != "venda" || o.PessoaID == nil {
		return nil
	}
	tag, err := tx.Exec(ctx, `INSERT INTO evento_marcas (tenant_id, chave, expira_em) VALUES (app_tenant(), $1, current_date + 90) ON CONFLICT DO NOTHING`,
		eventos.CreditoEstourado+":"+o.ID.String())
	if err != nil || tag.RowsAffected() == 0 {
		return err
	}
	return eventos.PublicarNaLoja(ctx, tx, eventos.CreditoEstourado, *o.PessoaID, &o.LojaID, map[string]any{
		"id": *o.PessoaID, "pedido_id": o.ID, "loja_id": o.LojaID, "limite": num.S2(limite), "esta_venda": num.S2(aberto), "liberado_por": liberadoPor})
}

type chaveLiberacao struct{}

type liberacaoLimite struct {
	gerente   string
	registrar func(ctx context.Context, tx pgx.Tx, pedidoID uuid.UUID, valorRef string) error
}

// ComLiberacaoLimite devolve o contexto em que conferirLimite deixa passar a venda que estoura o limite, registrando quem liberou.
// Quem chama já conferiu o código de gerente; a liberação vale só para a operação do contexto, não fica gravada no cliente.
// registrar (opcional) grava a linha da trilha «quem liberou» (GER-01) na mesma transação; recebe o limite do cliente como referência.
func ComLiberacaoLimite(ctx context.Context, gerente string, registrar func(ctx context.Context, tx pgx.Tx, pedidoID uuid.UUID, valorRef string) error) context.Context {
	return context.WithValue(ctx, chaveLiberacao{}, liberacaoLimite{gerente, registrar})
}

// mesmoDia compara o último dia do desconto por antecipação (nil = não tem) com o que a parcela pede (zero = não tem).
func mesmoDia(a *time.Time, b time.Time) bool {
	if a == nil || b.IsZero() {
		return a == nil && b.IsZero()
	}
	return a.Format(time.DateOnly) == b.Format(time.DateOnly)
}

// baixarAutomatico quita o valor sem passar pelas travas de situação: quem vende ou compra não precisa poder baixar.
func baixarAutomatico(ctx context.Context, tx pgx.Tx, id uuid.UUID, valor decimal.Decimal, forma, conta uuid.UUID, data time.Time, obs string) error {
	if err := conferirFechamento(ctx, tx, data); err != nil { // OE-01
		return err
	}
	p := authctx.Atual(ctx)
	var criador *uuid.UUID
	if a := p.AtorID(); a != uuid.Nil {
		criador = &a
	}
	baixa := uuid.Must(uuid.NewV7())
	if _, err := tx.Exec(ctx, `INSERT INTO lancamento_baixas (id, tenant_id, lancamento_id, data, valor, forma_id, conta_id, observacao, ator_nome, automatica, created_by)
		VALUES ($1, app_tenant(), $2, $3, $4, $5, $6, $7, $8, true, $9)`, baixa, id, data, valor, forma, conta, num.Nz(obs), p.Nome, criador); err != nil {
		return err
	}
	if err := recalcularSemTrava(ctx, tx, id); err != nil {
		return err
	}
	if err := acertarPagamentos(ctx, tx, true, baixa); err != nil {
		return err
	}
	return audit.Log(ctx, tx, "lancamento", id, "baixa", map[string]any{"valor": num.S2(valor), "parcial": false, "data": data.Format("2006-01-02"), "baixa_id": baixa, "automatica": true})
}

func conferirPrazo(ctx context.Context, tx pgx.Tx, o Origem, lim *acesso.LimitesDoDocumento, c cadastros.Credito) error {
	conferir := func(n acesso.LimiteEfetivo, valor decimal.Decimal) error {
		switch n.Classificar(valor) {
		case acesso.FaixaNegado:
			return apperr.Conflict("O crédito do cliente não permite esta venda a prazo.")
		case acesso.FaixaAprovacao:
			l, ok := ctx.Value(chaveLiberacao{}).(liberacaoLimite)
			if !ok {
				return apperr.ConflictCode(apperr.CodigoLimiteCredito, "A venda a prazo exige liberação do gerente.")
			}
			return audit.Log(ctx, tx, "pedido", o.ID, "prazo_liberado", map[string]any{"liberado_por": l.gerente, "chave": n.Chave})
		}
		return nil
	}
	if n, ok := lim.Numero("credito.venda_prazo_sem_limite"); ok && c.LimiteCadastrado == nil {
		if err := conferir(n, decimal.NewFromInt(1)); err != nil {
			return err
		}
	}
	if n, ok := lim.Numero("credito.dias_atraso_max"); ok {
		dias, err := cadastros.AtrasoCredito(ctx, tx, *o.PessoaID, o.ID, br.HojeData())
		if err != nil {
			return err
		}
		if dias > 0 {
			return conferir(n, decimal.NewFromInt(int64(dias)))
		}
	}
	return nil
}

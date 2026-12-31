package consumo

// Tetos acumulados fora do pedido (PERM-12): o que a pessoa paga no dia e o que compra no mês. Uma regra só, chamada depois de toda
// gravação do documento (baixa ou compra), com o que ele valia antes e o que vale como ficou gravado:
//   - a gravação que o faz valer mais passa por inteiro para quem a fez, no limite dela (assim ninguém aumenta o documento de outro
//     fora do próprio teto); se outra pessoa o tinha, o saldo dela volta;
//   - cancelar, estornar ou diminuir devolve a quem tinha, no período de onde saiu;
//   - o aumento conta no dia ou no mês em que é feito, mesmo num documento antigo;
//   - o que o documento já valia sem registro (gravado fora de «ativo») não é cobrado: conta só o que passar disso;
//   - gravar sem mudar o valor não mexe em nada nem pede código.

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/shopspring/decimal"

	"nitrous/api/internal/platform/acesso"
	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/audit"
	"nitrous/api/internal/platform/authctx"
	"nitrous/api/internal/platform/br"
)

// As chaves dos tetos acumulados de pagamento e de compra.
const (
	PagamentosDia = "financeiro.pagamentos_dia_valor"
	ComprasMes    = "compras.mensal_valor"
)

// Gerente confere o código de gerente fora de transação e devolve o nome de quem liberou (vendas.Service).
type Gerente interface {
	ConferirCodigoGerente(ctx context.Context, codigo string) (string, error)
}

type chaveLiberacaoTeto struct{}

// ComGerente devolve o contexto em que os tetos acumulados aceitam o excesso da faixa de aprovação (o teto continua negando). Sem
// código, ou com os módulos das chaves todos fora de «ativo», o contexto vem como está. A liberação vale para o pedido inteiro (a
// compra paga no ato passa pelos dois tetos). Chame FORA de transação (o Argon2id do código).
func ComGerente(ctx context.Context, g Gerente, codigo string, chaves ...string) (context.Context, error) {
	ativo := slices.ContainsFunc(chaves, func(k string) bool { return acesso.ModoDaChave(authctx.Atual(ctx).AcessoModos, k) == acesso.ModoAtivo })
	if strings.TrimSpace(codigo) == "" || g == nil || !ativo {
		return ctx, nil
	}
	nome, err := g.ConferirCodigoGerente(ctx, codigo)
	if err != nil {
		return ctx, err
	}
	return context.WithValue(ctx, chaveLiberacaoTeto{}, nome), nil
}

// Documento é o que consome um teto acumulado.
type Documento struct {
	Chave string
	ID    uuid.UUID // id no livro-razão: a baixa ou a compra
	Loja  uuid.UUID
	Antes decimal.Decimal // quanto ele consumia antes desta gravação (zero no documento novo)
	Valor decimal.Decimal // quanto consome como ficou gravado; zero = não consome mais
	Quem  uuid.UUID       // de quem é o consumo quando sobe; vazio = quem grava
	// Entidade e EntidadeID são onde o histórico aparece.
	Entidade   string
	EntidadeID uuid.UUID
	// Aprovada gasta a aprovação remota que libera este excesso (aprovacao.TetoAprovado): valor é o que o documento vale como ficou
	// gravado, periodo o dia ou o mês em que o aumento entrou, quem é quem consome. Devolve quem aprovou e o pedido. Nil = só o código
	// do gerente libera.
	Aprovada func(ctx context.Context, tx pgx.Tx, chave, periodo string, quem uuid.UUID, valor decimal.Decimal) (por string, pedido uuid.UUID, ok bool, err error)
}

// parcela é o que o livro-razão guarda de um documento num dia ou mês. A primeira usa o id dele; o aumento feito num período seguinte
// vira outra, presa a ele por documento_id.
type parcela struct {
	ID, Dono uuid.UUID
	Periodo  time.Time
	Valor    decimal.Decimal
}

// Acertar leva o livro-razão ao documento, na transação dele. Fora de «ativo» só devolve saldo, nunca consome nem barra. Acima do
// livre pede o código de gerente; acima do teto nada libera. O aumento conta no dia (ou no mês) em que acontece, e o que diminui
// volta de onde saiu, da parcela mais nova para a mais antiga: aumentar um documento antigo não escapa do teto de agora, e diminuir
// não abre espaço em outro período.
func Acertar(ctx context.Context, tx pgx.Tx, d Documento) error {
	p := authctx.Atual(ctx)
	valor := d.Valor.Round(2)
	sobe := valor.GreaterThan(d.Antes.Round(2))
	if sobe && acesso.ModoDaChave(p.AcessoModos, d.Chave) != acesso.ModoAtivo {
		return nil
	}
	rows, err := tx.Query(ctx, `SELECT pedido_id, usuario_id, periodo, valor FROM limite_consumo_eventos
		WHERE chave=$2 AND (pedido_id=$1 OR documento_id=$1) ORDER BY periodo DESC, pedido_id FOR UPDATE`, d.ID, d.Chave)
	if err != nil {
		return err
	}
	partes, err := pgx.CollectRows(rows, pgx.RowToStructByPos[parcela])
	if err != nil {
		return err
	}
	var dono uuid.UUID
	var guardado decimal.Decimal
	for _, x := range partes {
		if x.Valor.IsPositive() {
			dono, guardado = x.Dono, guardado.Add(x.Valor)
		}
	}
	alvo := valor // o que deve ficar registrado; o que o documento já valia sem registro fica de fora
	if semRegistro := d.Antes.Round(2).Sub(guardado); semRegistro.IsPositive() {
		alvo = decimal.Max(decimal.Zero, valor.Sub(semRegistro))
	}
	quem := d.Quem
	if quem == uuid.Nil {
		quem = p.Beneficiado()
	}
	gravar := func(id uuid.UUID, n acesso.LimiteEfetivo, para decimal.Decimal) (*acesso.Excesso, error) {
		return consumir(ctx, tx, d.Entidade, d.EntidadeID, id, quem, n, para)
	}
	// tirar devolve a quem tinha, a começar pela parcela mais nova
	tirar := func(sobra decimal.Decimal) error {
		for i, x := range partes {
			t := decimal.Min(x.Valor, sobra)
			if !t.IsPositive() {
				continue
			}
			partes[i].Valor, sobra = x.Valor.Sub(t), sobra.Sub(t)
			if _, err := gravar(x.ID, acesso.LimiteEfetivo{Chave: d.Chave}, partes[i].Valor); err != nil {
				return err
			}
		}
		return nil
	}
	if sobe && quem == uuid.Nil { // rotina sem pessoa por trás
		return nil
	}
	if sobe && guardado.IsPositive() && dono != quem { // quem aumenta assume o documento inteiro
		if err := tirar(guardado); err != nil {
			return err
		}
		guardado = decimal.Zero
	}
	if !sobe || !alvo.GreaterThan(guardado) {
		return tirar(guardado.Sub(alvo))
	}
	// o que falta entra no período de agora: na parcela dele; senão na primeira, se estiver zerada; senão numa nova
	atual := periodo(d.Chave, hoje())
	id, base, primeira := uuid.Nil, decimal.Zero, decimal.Zero
	for _, x := range partes {
		if x.Valor.IsPositive() && x.Periodo.Format(time.DateOnly) == atual {
			id, base = x.ID, x.Valor
		}
		if x.ID == d.ID {
			primeira = x.Valor
		}
	}
	if id == uuid.Nil {
		if id = d.ID; primeira.IsPositive() {
			id = uuid.NewSHA1(d.ID, []byte(atual))
		}
	}
	n, err := limiteDe(ctx, tx, quem, d.Loja, d.Chave)
	if err != nil {
		return err
	}
	e, err := gravar(id, n, base.Add(alvo.Sub(guardado)))
	if err != nil {
		return err
	}
	if id != d.ID {
		if _, err := tx.Exec(ctx, `UPDATE limite_consumo_eventos SET documento_id=$1 WHERE pedido_id=$2 AND chave=$3`, d.ID, id, d.Chave); err != nil {
			return err
		}
	}
	if e == nil {
		return nil
	}
	// o recebimento gasta o teto do comprador: quem recebe precisa saber que não é o seu
	mensagem := func(limite *decimal.Decimal) string {
		msg := mensagemDoTeto(d.Chave, e.Valor, limite)
		if d.Chave == ComprasMes && quem != p.Beneficiado() {
			msg = strings.Replace(msg, NomeDoTeto(d.Chave), NomeDoTeto(d.Chave)+" do comprador", 1)
		}
		return msg
	}
	if e.Faixa == acesso.FaixaNegado {
		return apperr.ConflictCode("limite-negado", mensagem(n.Teto)+" A liberação do gerente não autoriza este valor.")
	}
	dados := func(por string) map[string]any {
		return map[string]any{"chave": d.Chave, "liberado_por": por, "total": e.Valor.StringFixed(2)}
	}
	// o código digitado vale primeiro: a aprovação remota fica para outra operação
	if gerente, ok := ctx.Value(chaveLiberacaoTeto{}).(string); ok {
		return audit.Log(ctx, tx, d.Entidade, d.EntidadeID, "teto_liberado_gerente", dados(gerente))
	}
	if d.Aprovada != nil {
		por, pedido, ok, err := d.Aprovada(ctx, tx, d.Chave, atual, quem, valor)
		if err != nil {
			return err
		}
		if ok {
			extra := dados(por)
			extra["aprovacao_id"] = pedido
			return audit.Log(ctx, tx, d.Entidade, d.EntidadeID, "teto_liberado_aprovacao", extra)
		}
	}
	return apperr.InvalidCode(apperr.CodigoGerenteExigido, map[string]string{"codigo_gerente": mensagem(n.Livre) + " Solicite a liberação do gerente."})
}

// NomeDoTeto é o nome que as telas e os pedidos de aprovação mostram.
func NomeDoTeto(chave string) string {
	switch chave {
	case PagamentosDia:
		return "Pagamentos no dia"
	case ComprasMes:
		return "Teto mensal de compras"
	}
	return ""
}

// PeriodoAtual é o dia (ou o mês) em que um aumento entra agora, e quanto falta para ele acabar.
func PeriodoAtual(chave string) (periodoISO string, falta time.Duration) {
	d := hoje()
	info, _ := acesso.InfoLimite(chave)
	proximo := d.AddDate(0, 0, 1)
	if info.Acumula == acesso.AcumulaMes {
		proximo = br.InicioMes(d).AddDate(0, 1, 0)
	}
	a := relogio().In(br.Fuso)
	fim := time.Date(proximo.Year(), proximo.Month(), proximo.Day(), 0, 0, 0, 0, br.Fuso)
	return periodo(chave, d), fim.Sub(a)
}

// Previsao é onde a pessoa ficaria, no período de agora, somando um valor: os limites dela, o que já usou e a faixa em que cairia.
type Previsao struct {
	Usado, Total decimal.Decimal
	Livre, Teto  *decimal.Decimal
	Faixa        acesso.FaixaLimite // livre, aprovacao ou negado
}

// PreverTeto diz o que aconteceria se a pessoa consumisse «mais» agora, sem gravar nada. Só com o módulo da chave em «ativo»; fora dele, ou
// sem pessoa, a faixa é livre.
func PreverTeto(ctx context.Context, tx pgx.Tx, quem, loja uuid.UUID, chave string, mais decimal.Decimal) (Previsao, error) {
	out := Previsao{Faixa: acesso.FaixaLivre}
	if quem == uuid.Nil || !mais.IsPositive() || acesso.ModoDaChave(authctx.Atual(ctx).AcessoModos, chave) != acesso.ModoAtivo {
		return out, nil
	}
	n, err := limiteDe(ctx, tx, quem, loja, chave)
	if err != nil {
		return out, err
	}
	usado, extra, err := LerConsumo(ctx, tx, quem, chave, hoje())
	if err != nil {
		return out, err
	}
	out.Usado, out.Livre, out.Teto = usado, n.Livre, n.Teto
	out.Total = usado.Add(mais.Round(2))
	out.Faixa = classificar(n, out.Total, out.Total.Sub(extra))
	return out, nil
}

func mensagemDoTeto(chave string, total decimal.Decimal, limite *decimal.Decimal) string {
	nome, periodo := NomeDoTeto(chave), "de hoje"
	if chave == ComprasMes {
		periodo = "deste mês"
	}
	msg := fmt.Sprintf("%s: o total %s ficaria em %s", nome, periodo, br.Reais(total))
	if limite != nil {
		msg += fmt.Sprintf(", acima do limite de %s", br.Reais(*limite))
	}
	return msg + "."
}

// limiteDe é o limite em vigor para a pessoa que vai consumir. Sem limite configurado, volta só a chave: o consumo é registrado e
// nada barra.
func limiteDe(ctx context.Context, tx pgx.Tx, quem, loja uuid.UUID, chave string) (acesso.LimiteEfetivo, error) {
	p := authctx.Atual(ctx)
	if quem != p.Beneficiado() {
		p.Tipo, p.UserID, p.LojasDe, p.Beneficiario, p.Delegacao = "usuario", quem, uuid.Nil, uuid.Nil, nil
		ctx = authctx.With(ctx, p)
	}
	l, err := acesso.CarregarLimites(ctx, tx, p, loja, []string{chave}, time.Now())
	if err != nil {
		return acesso.LimiteEfetivo{}, err
	}
	n, _ := l.Numero(chave)
	n.Chave = chave
	return n, nil
}

package mensalidades

// O lado da empresa (rotas de «Meu plano», 72B). A empresa é sempre a da sessão. Quem confere config.empresa é o service. A assinatura e as
// faturas são lidas pelas funções app_mensalidade_*(); o catálogo, os termos e a isenção, em tx do papel sys filtrada pela empresa da sessão.

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/shopspring/decimal"

	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/authctx"
	"nitrous/api/internal/platform/br"
	"nitrous/api/internal/platform/eventos"
	"nitrous/api/internal/platform/httpapi"
	"nitrous/api/internal/platform/perms"
)

const permAssinatura = "config.empresa"

func sessao(ctx context.Context) (authctx.Principal, error) {
	p, ok := authctx.From(ctx)
	if !ok || p.TenantID == uuid.Nil {
		return p, apperr.Forbidden("Acesso restrito aos usuários da empresa.")
	}
	return p, nil
}

// quemContrata exige um usuário da própria empresa com config.empresa: nem chave de API, nem agente, nem suporte mudam a assinatura.
func (s *Service) quemContrata(ctx context.Context) (authctx.Principal, error) {
	p, err := sessao(ctx)
	if err != nil {
		return p, err
	}
	if !s.Ligada() {
		return p, apperr.Conflict("A cobrança das mensalidades não está ativada.")
	}
	if err := perms.Require(ctx, permAssinatura); err != nil {
		return p, err
	}
	if p.Tipo != "usuario" || p.Suporte != nil || p.UserID == uuid.Nil {
		return p, apperr.Forbidden("Somente um usuário da empresa, com o próprio acesso, pode alterar a assinatura.")
	}
	return p, nil
}

// assinaturaDaSessao lê o que a empresa vê da própria assinatura (tx da empresa); nil sem assinatura.
func assinaturaDaSessao(ctx context.Context, tx pgx.Tx) (*assinatura, error) {
	var a assinatura
	var ad, mu []byte
	var motivo *string
	err := tx.QueryRow(ctx, `SELECT ciclo, plano, valor, adicionais, estado, proximo_vencimento, pago_ate, atraso_desde, restrita_desde,
			restricao_motivo, cancela_no_fim, cancelada_em, mudanca FROM app_mensalidade_assinatura()`).Scan(&a.Ciclo, &a.Plano, &a.Valor, &ad, &a.Estado,
		&a.Proximo, &a.PagoAte, &a.AtrasoDesde, &a.RestritaDesde, &motivo, &a.CancelaNoFim, &a.CanceladaEm, &mu)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	if motivo != nil {
		a.RestricaoMotivo = *motivo
	}
	if err := json.Unmarshal(ad, &a.Adicionais); err != nil {
		return nil, err
	}
	if len(mu) > 0 {
		if err := json.Unmarshal(mu, &a.Mudanca); err != nil {
			return nil, err
		}
	}
	return &a, nil
}

const colunasDaEmpresa = `id, tipo, descricao, estado, competencia, vencimento, periodo_fim, pago_em, valor_cheio, desconto, valor, link,
	link_boleto, forma, estornado, estorno_url, nota_id, nota_situacao`

func faturasDaSessao(ctx context.Context, tx pgx.Tx, fim string, args ...any) ([]FaturaMensalidade, error) {
	rows, err := tx.Query(ctx, `SELECT `+colunasDaEmpresa+` FROM app_mensalidade_faturas() `+fim, args...) // x:ok sql: trechos constantes
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (FaturaMensalidade, error) {
		var f fatura
		if err := r.Scan(&f.ID, &f.Tipo, &f.Descricao, &f.Estado, &f.Competencia, &f.Vencimento, &f.PeriodoFim, &f.PagoEm, &f.ValorCheio, &f.Desconto,
			&f.Valor, &f.Link, &f.LinkBoleto, &f.Forma, &f.Estornado, &f.EstornoURL, &f.Nota, &f.NotaSituacao); err != nil {
			return FaturaMensalidade{}, err
		}
		return f.publica(), nil
	})
}

func publicos(ad []adicional) []AdicionalAssinatura {
	out := []AdicionalAssinatura{}
	for _, a := range ad {
		out = append(out, AdicionalAssinatura{Servico: a.Servico, Nome: a.Nome, Valor: a.Valor.StringFixed(2)})
	}
	return out
}

func contratavel(l []planoPreco) []PlanoContratavel {
	out := []PlanoContratavel{}
	for _, p := range l {
		o := PlanoContratavel{Plano: p.Codigo, Nome: p.Nome}
		if v, ok := p.preco(CicloMensal); ok {
			o.PrecoMensal = v.StringFixed(2)
		}
		if v, ok := p.preco(CicloAnual); ok {
			o.PrecoAnual = v.StringFixed(2)
		}
		out = append(out, o)
	}
	return out
}

func nomeDoPlano(l []planoPreco, codigo string) string {
	if p, ok := acharPlano(l, codigo); ok {
		return p.Nome
	}
	return codigo
}

// Conta devolve a situação da assinatura. Não exige permissão além da sessão (como GET /conta/plano); sem config.empresa não traz fatura.
func (s *Service) Conta(ctx context.Context) (ContaAssinatura, error) {
	o := ContaAssinatura{Situacao: SituacaoDesligada, Adicionais: []AdicionalAssinatura{}, Planos: []PlanoContratavel{}}
	p, err := sessao(ctx)
	if err != nil || !s.Ligada() {
		return o, err
	}
	o.Ligada = true
	var isenta, precoMensal bool
	var planos []planoPreco
	var t *termo
	var regua ReguaCobranca
	if err := s.db.SysTx(ctx, func(tx pgx.Tx) error {
		e, err := lerEmpresa(ctx, tx, p.TenantID)
		if err != nil {
			return err
		}
		if isenta, err = s.isenta(ctx, tx, p.TenantID); err != nil {
			return err
		}
		if planos, err = planosDe(ctx, tx, e); err != nil {
			return err
		}
		if t, err = s.termosVigentes(ctx, tx); err != nil {
			return err
		}
		if regua, err = lerRegua(ctx, tx); err != nil {
			return err
		}
		return tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM plataforma_faturas WHERE empresa_id = $1 AND estado = 'a_enviar')`, p.TenantID).
			Scan(&o.ProvedorComFalha)
	}); err != nil {
		return o, err
	}
	o.Planos = contratavel(planos)
	precoMensal = slices.ContainsFunc(o.Planos, func(x PlanoContratavel) bool { return x.PrecoMensal != "" })
	var a *assinatura
	var abertas []FaturaMensalidade
	if err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		var err error
		if a, err = assinaturaDaSessao(ctx, tx); err != nil {
			return err
		}
		if abertas, err = faturasDaSessao(ctx, tx, `WHERE estado IN ('aberta', 'vencida') ORDER BY vencimento, criada_em, id LIMIT 1`); err != nil {
			return err
		}
		if t == nil {
			return nil
		}
		o.TermosVersao = t.Versao
		return tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM termos_aceites WHERE user_id = $1 AND termo_id = $2)`, p.UserID, t.ID).Scan(&o.TermosAceitos)
	}); err != nil {
		return o, err
	}
	if a != nil {
		o.Ciclo, o.Plano, o.PlanoNome = a.Ciclo, a.Plano, nomeDoPlano(planos, a.Plano)
		o.Valor, o.ValorTotal = a.Valor.StringFixed(2), total(a.Valor, a.Adicionais).StringFixed(2)
		o.Adicionais = publicos(a.Adicionais)
		o.PagoAte = dataOpc(a.PagoAte)
		if m := a.Mudanca; m != nil {
			o.Mudanca = &MudancaAssinatura{Ciclo: m.Ciclo, Plano: m.Plano, PlanoNome: m.PlanoNome, Valor: m.Valor.StringFixed(2),
				Adicionais: publicos(m.Adicionais), ValeEm: data(m.ValeEm)}
		}
		if a.Estado != AssinaturaCancelada && !a.CancelaNoFim {
			o.ProximoVencimento = dataOpc(a.Proximo)
		}
		if a.CancelaNoFim {
			o.CancelaEm = dataOpc(a.PagoAte)
		}
	}
	if len(abertas) > 0 {
		o.ProximoVencimento = abertas[0].Vencimento
		if perms.Has(ctx, permAssinatura) {
			o.FaturaAberta = &abertas[0]
		}
	}
	switch {
	case isenta:
		o.Situacao = SituacaoIsenta
	case a == nil && !precoMensal:
		o.Situacao = SituacaoSemPreco
	case a == nil && t == nil:
		o.Situacao = SituacaoSemTermos
	case a == nil:
		o.Situacao = SituacaoSemAssinatura
	case a.Estado == AssinaturaCancelada:
		o.Situacao = SituacaoCancelada
	case a.RestritaDesde != nil:
		o.Situacao = SituacaoSomenteConsulta
	case a.CancelaNoFim:
		o.Situacao = SituacaoCancelamentoAgendado
	case a.AtrasoDesde != nil:
		o.Situacao = SituacaoEmAtraso
		o.RestricaoEm = data(a.AtrasoDesde.AddDate(0, 0, regua.RestringirDias))
	case a.Estado == AssinaturaAguardando:
		o.Situacao = SituacaoAguardandoPagamento
	default:
		o.Situacao = SituacaoEmDia
	}
	return o, nil
}

// Faturas lista as faturas da empresa (ordena por vencimento, valor ou estado).
func (s *Service) Faturas(ctx context.Context, q httpapi.ListParams) (httpapi.Page[FaturaMensalidade], error) {
	out := httpapi.Page[FaturaMensalidade]{Items: []FaturaMensalidade{}, Page: max(q.Page, 1), PerPage: q.PerPage}
	if out.PerPage <= 0 {
		out.PerPage = 25
	}
	if _, err := sessao(ctx); err != nil {
		return out, err
	}
	if err := perms.Require(ctx, permAssinatura); err != nil {
		return out, err
	}
	campo, sentido := q.Sort, "ASC"
	if q.Order == "desc" {
		sentido = "DESC"
	}
	switch campo {
	case "":
		campo, sentido = "vencimento", "DESC"
	case "vencimento", "valor", "estado":
	default:
		f := apperr.Fields{}
		f.Add("sort", "Ordene por vencimento, valor ou estado.")
		return out, f.Err()
	}
	if !s.Ligada() {
		return out, nil
	}
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		if err := tx.QueryRow(ctx, `SELECT count(*) FROM app_mensalidade_faturas()`).Scan(&out.Total); err != nil {
			return err
		}
		l, err := faturasDaSessao(ctx, tx, `ORDER BY `+campo+` `+sentido+`, criada_em DESC, id LIMIT $1 OFFSET $2`, out.PerPage, (out.Page-1)*out.PerPage)
		if err == nil {
			out.Items = append(out.Items, l...)
		}
		return err
	})
	return out, err
}

// escolha é o pedido já conferido contra o catálogo.
type escolha struct {
	ciclo, plano, nome string
	valor              decimal.Decimal
	ad                 []adicional
	planos             []planoPreco
}

// escolher confere plano, ciclo e adicionais. O preço do que já está contratado não muda com o catálogo (R6).
func (s *Service) escolher(ctx context.Context, tx pgx.Tx, e empresaRegistro, a *assinatura, in PedidoAssinatura) (escolha, error) {
	c := escolha{ciclo: in.Ciclo, plano: in.Plano}
	f := apperr.Fields{}
	if c.ciclo != CicloMensal && c.ciclo != CicloAnual {
		f.Add("ciclo", "Escolha o ciclo mensal ou anual.")
		return c, f.Err()
	}
	planos, err := planosDe(ctx, tx, e)
	if err != nil {
		return c, err
	}
	p, ok := acharPlano(planos, in.Plano)
	if !ok {
		f.Add("plano", "Plano indisponível para contratação.")
		return c, f.Err()
	}
	c.nome, c.planos = p.Nome, planos
	vigente := a != nil && a.Estado != AssinaturaCancelada
	if vigente && a.Plano == c.plano && a.Ciclo == c.ciclo {
		c.valor = a.Valor
	} else if c.valor, ok = p.preco(c.ciclo); !ok {
		f.Add("ciclo", "O plano "+p.Nome+" não tem preço neste ciclo.")
		return c, f.Err()
	}
	liberados, err := s.adicionaisLiberados(ctx, tx, e.ID, p, c.ciclo)
	if err != nil {
		return c, err
	}
	if vigente && a.Ciclo == c.ciclo {
		for i, x := range liberados {
			if j := slices.IndexFunc(a.Adicionais, func(y adicional) bool { return y.Servico == x.Servico }); j >= 0 {
				liberados[i].Valor = a.Adicionais[j].Valor
			}
		}
	}
	if in.Adicionais == nil {
		c.ad = liberados
		return c, nil
	}
	c.ad = []adicional{}
	for _, codigo := range *in.Adicionais {
		i := slices.IndexFunc(liberados, func(y adicional) bool { return y.Servico == codigo })
		if i < 0 {
			f.Add("adicionais", "Há um adicional não liberado para a empresa. A inclusão é feita pelo Nitrous.")
			return c, f.Err()
		}
		if !slices.ContainsFunc(c.ad, func(y adicional) bool { return y.Servico == codigo }) {
			c.ad = append(c.ad, liberados[i])
		}
	}
	return c, nil
}

// Como uma alteração vale (R14, R15).
const (
	semMudanca  = "sem_mudanca"
	valeJa      = "vale_ja"      // sem nada pago: a primeira fatura é refeita
	ampliacao   = "ampliacao"    // vale já, com proporcional
	naRenovacao = "na_renovacao" // redução ou troca de ciclo
)

// prazo, em dias, da fatura proporcional
const prazoProporcionalDias = 3

type decisao struct {
	como         string
	proporcional decimal.Decimal
	fim          time.Time // último dia do período em curso
	valeEm       time.Time // início do primeiro período com os valores novos
}

func mesmosAdicionais(x, y []adicional) bool {
	return len(x) == len(y) && !slices.ContainsFunc(x, func(a adicional) bool {
		return !slices.ContainsFunc(y, func(b adicional) bool { return a.Servico == b.Servico })
	})
}

// proximaAberta é a mensalidade do próximo período já gerada e ainda sem pagamento; nil quando não há.
func (s *Service) proximaAberta(ctx context.Context, tx pgx.Tx, a *assinatura) (*fatura, error) {
	if a.InicioPeriodo == nil || !a.InicioPeriodo.After(s.hoje()) {
		return nil, nil
	}
	l, err := faturas(ctx, tx, `empresa_id = $1 AND tipo = 'mensalidade' AND competencia = $2 AND `+abertas, a.Empresa, *a.InicioPeriodo)
	if err != nil || len(l) == 0 {
		return nil, err
	}
	return l[0], nil
}

// decidir diz como a escolha se aplica a uma assinatura vigente.
func (s *Service) decidir(a *assinatura, c escolha, proxima *fatura) decisao {
	d := decisao{como: semMudanca}
	if c.plano == a.Plano && c.ciclo == a.Ciclo && mesmosAdicionais(c.ad, a.Adicionais) {
		return d
	}
	if a.Estado == AssinaturaAguardando {
		d.como = valeJa
		return d
	}
	d.como = naRenovacao
	if a.Proximo != nil {
		d.valeEm = *a.Proximo
	}
	if proxima != nil {
		d.valeEm = proxima.Competencia
	}
	if c.ciclo != a.Ciclo || a.InicioPeriodo == nil || a.Proximo == nil {
		return d
	}
	hoje := s.hoje()
	inicio, prox := *a.InicioPeriodo, *a.Proximo
	if inicio.After(hoje) { // a próxima fatura já foi gerada: o período em curso é o anterior
		inicio, prox = somarMeses(inicio, -mesesDoCiclo(a.Ciclo), a.DiaCiclo), inicio
	}
	d.fim = prox.AddDate(0, 0, -1)
	novo, antigo := total(c.valor, c.ad), total(a.Valor, a.Adicionais)
	if novo.GreaterThan(antigo) {
		d.como = ampliacao
		d.proporcional = proporcional(novo.Sub(antigo), dias(hoje, prox), dias(inicio, prox))
		if d.proporcional.LessThan(decimal.NewFromInt(minimoProporcional)) {
			d.proporcional = decimal.Zero
		}
	}
	return d
}

// refazer cancela a mensalidade aberta e gera outra para o mesmo período, com os valores atuais e o mesmo vencimento.
func (s *Service) refazer(ctx context.Context, tx pgx.Tx, a *assinatura, f *fatura) ([]aviso, []*fatura, error) {
	if f == nil {
		return nil, nil, nil
	}
	canceladas, err := cancelarAbertas(ctx, tx, a.Empresa, func(x *fatura) bool { return x.ID == f.ID })
	if err != nil {
		return nil, nil, err
	}
	inicio := f.Competencia
	a.Proximo = &inicio
	av, err := s.gerarMensalidade(ctx, tx, a, f.Vencimento)
	return av, canceladas, err
}

// alterarTx aplica a escolha a uma assinatura vigente e devolve as cobranças a excluir no provedor.
func (s *Service) alterarTx(ctx context.Context, tx pgx.Tx, a *assinatura, c escolha) ([]aviso, []*fatura, error) {
	proxima, err := s.proximaAberta(ctx, tx, a)
	if err != nil {
		return nil, nil, err
	}
	d := s.decidir(a, c, proxima)
	aplicarEscolha := func() {
		a.Ciclo, a.Plano, a.Valor, a.Adicionais, a.Mudanca = c.ciclo, c.plano, c.valor, c.ad, nil
	}
	switch d.como {
	case semMudanca: // desfaz o que estava agendado
		if a.Mudanca == nil {
			return nil, nil, nil
		}
		a.Mudanca = nil
		return s.refazer(ctx, tx, a, proxima)
	case valeJa:
		l, err := faturas(ctx, tx, `empresa_id = $1 AND tipo = 'mensalidade' AND `+abertas, a.Empresa)
		if err != nil {
			return nil, nil, err
		}
		aplicarEscolha()
		if len(l) == 0 {
			return nil, nil, nil
		}
		return s.refazer(ctx, tx, a, l[len(l)-1])
	case naRenovacao:
		a.Mudanca = &mudanca{Ciclo: c.ciclo, Plano: c.plano, PlanoNome: c.nome, Valor: c.valor, Adicionais: c.ad, ValeEm: d.valeEm}
		return s.refazer(ctx, tx, a, proxima)
	}
	aplicarEscolha()
	canceladas, err := s.cobrarProporcional(ctx, tx, a, d, c.nome)
	if err != nil {
		return nil, nil, err
	}
	av, outras, err := s.refazer(ctx, tx, a, proxima)
	if err != nil {
		return nil, nil, err
	}
	if a.Estado == AssinaturaAtiva {
		if err := s.ativarEmpresa(ctx, tx, a); err != nil {
			return nil, nil, err
		}
	}
	return av, append(canceladas, outras...), nil
}

// cobrarProporcional gera a fatura da ampliação; uma segunda no mesmo dia soma a primeira, ainda sem pagamento, numa só.
func (s *Service) cobrarProporcional(ctx context.Context, tx pgx.Tx, a *assinatura, d decisao, plano string) ([]*fatura, error) {
	if !d.proporcional.IsPositive() {
		return nil, nil
	}
	hoje := s.hoje()
	p, err := precificar(ctx, tx, a, a.Ciclo, a.Valor, a.Adicionais, hoje)
	if err != nil || p.liberada {
		return nil, err
	}
	valor := d.proporcional
	canceladas, err := cancelarAbertas(ctx, tx, a.Empresa, func(x *fatura) bool { return x.Tipo == TipoProporcional && x.Competencia.Equal(hoje) })
	if err != nil {
		return nil, err
	}
	for _, f := range canceladas {
		valor = valor.Add(f.Valor)
	}
	fim := d.fim
	_, err = inserirFatura(ctx, tx, &fatura{ID: uuid.Must(uuid.NewV7()), Empresa: a.Empresa, Tipo: TipoProporcional, Estado: FaturaAEnviar,
		Descricao:   "Ampliação do plano para " + plano + ", proporcional de " + br.DataBRDe(hoje) + " a " + br.DataBRDe(fim),
		Competencia: hoje, PeriodoFim: &fim, ValorCheio: valor, Valor: valor, Vencimento: diaUtil(hoje.AddDate(0, 0, prazoProporcionalDias))})
	return canceladas, err
}

// primeiroVencimento: em teste, o último dia do teste; senão, em três dias (R7).
func (s *Service) primeiroVencimento(e empresaRegistro) time.Time {
	if e.Situacao == "teste" && e.TesteAte != nil && e.TesteAte.After(s.Now()) {
		return diaUtil(br.DiaEmBrasilia(*e.TesteAte))
	}
	return diaUtil(s.hoje().AddDate(0, 0, prazoPrimeiraDias))
}

// depois é o que sai ao provedor depois da mudança gravada.
func (s *Service) depois(ctx context.Context, empresa uuid.UUID, canceladas []*fatura) {
	s.cancelarNoProvedor(ctx, canceladas)
	s.enviarPendentes(ctx, empresa)
}

// aceitarTermos registra o aceite de quem contrata (a mesma prova do aceite na entrada do sistema).
func (s *Service) aceitarTermos(ctx context.Context, p authctx.Principal, versao int) (int, error) {
	var t *termo
	if err := s.db.SysTx(ctx, func(tx pgx.Tx) (e error) { t, e = s.termosVigentes(ctx, tx); return }); err != nil {
		return 0, err
	}
	if t == nil {
		return 0, apperr.Conflict("Os termos de uso ainda não foram publicados. A contratação fica disponível depois da publicação.")
	}
	if versao != t.Versao {
		return 0, apperr.Conflict("Leia e aceite a versão atual dos termos de uso para contratar.")
	}
	return t.Versao, s.db.Tx(ctx, func(tx pgx.Tx) error {
		_, err := tx.Exec(ctx, `INSERT INTO termos_aceites (user_id, termo_id, aceito_em, ip, navegador) VALUES ($1,$2,$3,$4,$5) ON CONFLICT DO NOTHING`,
			p.UserID, t.ID, s.Now(), authctx.IP(ctx), authctx.UserAgent(ctx))
		return err
	})
}

// Contratar cria a assinatura e a primeira fatura (R2, R5, R7). Quem volta dentro do período já pago não é cobrado de novo por ele.
func (s *Service) Contratar(ctx context.Context, in PedidoAssinatura) (ContaAssinatura, error) {
	p, err := s.quemContrata(ctx)
	if err != nil {
		return ContaAssinatura{}, err
	}
	versao, err := s.aceitarTermos(ctx, p, in.TermosVersao)
	if err != nil {
		return ContaAssinatura{}, err
	}
	if _, err := s.dadosDeCobranca(ctx, p.TenantID); errors.Is(err, errSemDocumento) {
		return ContaAssinatura{}, apperr.Conflict("Cadastre o CNPJ ou o CPF da loja antes de contratar.")
	} else if err != nil {
		return ContaAssinatura{}, err
	}
	var canceladas []*fatura
	err = s.mudarEmpresa(ctx, p.TenantID, func(tx pgx.Tx, a *assinatura) ([]aviso, error) {
		canceladas = nil
		isenta, err := s.isenta(ctx, tx, p.TenantID)
		if err != nil {
			return nil, err
		}
		if isenta {
			return nil, apperr.Conflict("Esta empresa está isenta de mensalidade.")
		}
		if a != nil && a.Estado != AssinaturaCancelada && !a.CancelaNoFim {
			return nil, apperr.Conflict("A empresa já possui assinatura. Use a alteração de plano.")
		}
		e, err := lerEmpresa(ctx, tx, p.TenantID)
		if err != nil {
			return nil, err
		}
		c, err := s.escolher(ctx, tx, e, a, in)
		if err != nil {
			return nil, err
		}
		hoje := s.hoje()
		if a != nil && a.Estado != AssinaturaCancelada && a.PagoAte != nil && !a.PagoAte.Before(hoje) { // cancelamento agendado
			a.CancelaNoFim, a.CancelamentoMotivo, a.CanceladaEm, a.TermosVersao = false, "", nil, &versao
			av, l, err := s.alterarTx(ctx, tx, a, c)
			canceladas = l
			return av, err
		}
		nova := assinatura{Empresa: p.TenantID, Ciclo: c.ciclo, Plano: c.plano, Estado: AssinaturaAguardando, Valor: c.valor, Adicionais: c.ad,
			TermosVersao: &versao, ContratadaPor: &p.UserID, ContratadaEm: s.Now()}
		if a != nil {
			nova.Cliente, nova.PagoAte, nova.AtrasoDesde, nova.RestritaDesde, nova.RestricaoMotivo = a.Cliente, a.PagoAte, a.AtrasoDesde, a.RestritaDesde, a.RestricaoMotivo
			nova.DescontoPct, nova.DescontoValor, nova.DescontoAte = a.DescontoPct, a.DescontoValor, a.DescontoAte
		}
		av, l, err := s.primeiroPeriodo(ctx, tx, e, &nova)
		if err != nil {
			return nil, err
		}
		canceladas = l
		if a != nil {
			*a = nova
			return av, nil
		}
		return av, gravarAssinatura(ctx, tx, &nova)
	})
	if err != nil {
		return ContaAssinatura{}, err
	}
	s.depois(ctx, p.TenantID, canceladas)
	return s.Conta(ctx)
}

// primeiroPeriodo define quando a nova assinatura começa a cobrar: depois do que já está pago ou já faturado e em atraso; senão, agora.
func (s *Service) primeiroPeriodo(ctx context.Context, tx pgx.Tx, e empresaRegistro, a *assinatura) ([]aviso, []*fatura, error) {
	hoje := s.hoje()
	emDiante := func(ultimo time.Time) {
		prox := ultimo.AddDate(0, 0, 1)
		a.Proximo, a.DiaCiclo = &prox, prox.Day()
	}
	if a.PagoAte != nil && !a.PagoAte.Before(hoje) {
		a.Estado = AssinaturaAtiva
		emDiante(*a.PagoAte)
		return nil, nil, nil
	}
	canceladas, err := cancelarAbertas(ctx, tx, a.Empresa, func(f *fatura) bool { return f.Tipo != TipoAvulsa && !f.Vencimento.Before(hoje) })
	if err != nil {
		return nil, nil, err
	}
	vencidas, err := faturas(ctx, tx, `empresa_id = $1 AND tipo = 'mensalidade' AND periodo_fim >= $2 AND `+abertas, a.Empresa, hoje)
	if err != nil {
		return nil, nil, err
	}
	if len(vencidas) > 0 { // o período em curso já tem a sua cobrança
		emDiante(*vencidas[len(vencidas)-1].PeriodoFim)
		return nil, canceladas, nil
	}
	venc := s.primeiroVencimento(e)
	a.Proximo, a.DiaCiclo = &venc, venc.Day()
	av, err := s.gerarMensalidade(ctx, tx, a, venc)
	return av, canceladas, err
}

// vigente devolve erro quando não há assinatura que se possa alterar.
func vigente(a *assinatura) error {
	if a == nil || a.Estado == AssinaturaCancelada {
		return apperr.Conflict("A empresa não possui assinatura ativa.")
	}
	return nil
}

// Alterar amplia na hora (com proporcional) ou agenda a redução e a troca de ciclo (R14, R15). Repetir o plano atual desfaz o agendado.
func (s *Service) Alterar(ctx context.Context, in PedidoAssinatura) (ContaAssinatura, error) {
	p, err := s.quemContrata(ctx)
	if err != nil {
		return ContaAssinatura{}, err
	}
	var canceladas []*fatura
	err = s.mudarEmpresa(ctx, p.TenantID, func(tx pgx.Tx, a *assinatura) ([]aviso, error) {
		canceladas = nil
		if err := vigente(a); err != nil {
			return nil, err
		}
		if a.CancelaNoFim {
			return nil, apperr.Conflict("Retome a assinatura antes de alterar o plano.")
		}
		e, err := lerEmpresa(ctx, tx, p.TenantID)
		if err != nil {
			return nil, err
		}
		c, err := s.escolher(ctx, tx, e, a, in)
		if err != nil {
			return nil, err
		}
		av, l, err := s.alterarTx(ctx, tx, a, c)
		canceladas = l
		return av, err
	})
	if err != nil {
		return ContaAssinatura{}, err
	}
	s.depois(ctx, p.TenantID, canceladas)
	return s.Conta(ctx)
}

// Cancelar vale no fim do período pago (R18). Sem período pago em curso, vale na hora.
func (s *Service) Cancelar(ctx context.Context, in CancelamentoAssinatura) (ContaAssinatura, error) {
	p, err := s.quemContrata(ctx)
	if err != nil {
		return ContaAssinatura{}, err
	}
	motivo := strings.TrimSpace(in.Motivo)
	if n := len([]rune(motivo)); n < 3 || n > 500 {
		f := apperr.Fields{}
		f.Add("motivo", "Informe o motivo, com 3 a 500 caracteres.")
		return ContaAssinatura{}, f.Err()
	}
	var canceladas []*fatura
	err = s.mudarEmpresa(ctx, p.TenantID, func(tx pgx.Tx, a *assinatura) ([]aviso, error) {
		if err := vigente(a); err != nil {
			return nil, err
		}
		if a.CancelaNoFim {
			return nil, apperr.Conflict("O cancelamento já está agendado.")
		}
		hoje, agora := s.hoje(), s.Now()
		var err error
		if canceladas, err = cancelarAbertas(ctx, tx, a.Empresa, func(f *fatura) bool { return f.Tipo != TipoAvulsa && !f.Vencimento.Before(hoje) }); err != nil {
			return nil, err
		}
		a.CancelamentoMotivo, a.CanceladaEm, a.Mudanca = motivo, &agora, nil
		if a.PagoAte != nil && !a.PagoAte.Before(hoje) {
			prox := a.PagoAte.AddDate(0, 0, 1)
			inicio := somarMeses(prox, -mesesDoCiclo(a.Ciclo), a.DiaCiclo)
			a.CancelaNoFim, a.InicioPeriodo, a.Proximo = true, &inicio, &prox
			return nil, nil
		}
		a.Estado = AssinaturaCancelada
		if a.PagoAte != nil && a.RestritaDesde == nil {
			a.RestritaDesde, a.RestricaoMotivo = &agora, RestricaoCancelamento
			return []aviso{{empresa: a.Empresa, evento: eventos.MensalidadeAcessoRestrito, motivo: RestricaoCancelamento}}, nil
		}
		return nil, nil
	})
	if err != nil {
		return ContaAssinatura{}, err
	}
	s.cancelarNoProvedor(ctx, canceladas)
	return s.Conta(ctx)
}

// Retomar desfaz o cancelamento agendado.
func (s *Service) Retomar(ctx context.Context) (ContaAssinatura, error) {
	p, err := s.quemContrata(ctx)
	if err != nil {
		return ContaAssinatura{}, err
	}
	err = s.mudarEmpresa(ctx, p.TenantID, func(_ pgx.Tx, a *assinatura) ([]aviso, error) {
		if err := vigente(a); err != nil {
			return nil, err
		}
		if !a.CancelaNoFim {
			return nil, apperr.Conflict("Não há cancelamento agendado.")
		}
		a.CancelaNoFim, a.CancelamentoMotivo, a.CanceladaEm = false, "", nil
		return nil, nil
	})
	if err != nil {
		return ContaAssinatura{}, err
	}
	return s.Conta(ctx)
}

// perdas são os serviços e limites que a escolha deixa de oferecer (R15): nada é excluído.
func perdas(ctx context.Context, tx pgx.Tx, atual planoPreco, atuais []adicional, novo planoPreco, novos []adicional) ([]string, error) {
	rows, err := tx.Query(ctx, `SELECT codigo, nome FROM plataforma_servicos WHERE ativo ORDER BY ordem, codigo`)
	if err != nil {
		return nil, err
	}
	tem := func(p planoPreco, ad []adicional, codigo string) bool {
		return p.cobre(codigo) || slices.ContainsFunc(ad, func(a adicional) bool { return a.Servico == codigo })
	}
	out := []string{}
	var codigo, nome string
	if _, err := pgx.ForEachRow(rows, []any{&codigo, &nome}, func() error {
		if tem(atual, atuais, codigo) && !tem(novo, novos, codigo) {
			out = append(out, nome)
		}
		return nil
	}); err != nil {
		return nil, err
	}
	limite := func(antes, depois *int, rotulo string) {
		if depois != nil && (antes == nil || *depois < *antes) {
			out = append(out, "Limite de "+rotulo+" reduzido para "+strconv.Itoa(*depois))
		}
	}
	limite(atual.MaxUsuarios, novo.MaxUsuarios, "usuários")
	limite(atual.MaxLojas, novo.MaxLojas, "lojas")
	return out, nil
}

// Simular calcula sem gravar.
func (s *Service) Simular(ctx context.Context, in PedidoAssinatura) (SimulacaoAssinatura, error) {
	o := SimulacaoAssinatura{ValorAgora: "0.00", ValorRenovacao: "0.00", DescontoAplicado: "0.00", DeixaDeFuncionar: []string{}}
	p, err := s.quemContrata(ctx)
	if err != nil {
		return o, err
	}
	err = s.db.SysTx(ctx, func(tx pgx.Tx) error {
		e, err := lerEmpresa(ctx, tx, p.TenantID)
		if err != nil {
			return err
		}
		a, err := lerAssinatura(ctx, tx, p.TenantID)
		if err != nil {
			return err
		}
		c, err := s.escolher(ctx, tx, e, a, in)
		if err != nil {
			return err
		}
		base := &assinatura{Empresa: p.TenantID}
		if a != nil {
			base = a
		}
		agora := func(comp, venc time.Time) error {
			v, err := precificar(ctx, tx, base, c.ciclo, c.valor, c.ad, comp)
			if err == nil && !v.liberada {
				o.ValorAgora, o.VencimentoAgora = v.valor.StringFixed(2), data(venc)
			}
			return err
		}
		renovacao := func(comp time.Time) error {
			v, err := precificar(ctx, tx, base, c.ciclo, c.valor, c.ad, comp)
			if err == nil {
				o.ValorRenovacao, o.RenovacaoEm, o.DescontoAplicado = v.valor.StringFixed(2), data(comp), v.desconto.StringFixed(2)
			}
			return err
		}
		atual, temAtual := acharPlano(c.planos, e.Plano)
		novo, _ := acharPlano(c.planos, c.plano)
		atuais := []adicional{}
		if a != nil {
			atuais = a.Adicionais
		}
		if temAtual {
			if o.DeixaDeFuncionar, err = perdas(ctx, tx, atual, atuais, novo, c.ad); err != nil {
				return err
			}
		}
		if a == nil || a.Estado == AssinaturaCancelada {
			o.ValeAgora = true
			venc := s.primeiroVencimento(e)
			if a != nil && a.PagoAte != nil && !a.PagoAte.Before(s.hoje()) {
				return renovacao(a.PagoAte.AddDate(0, 0, 1))
			}
			if err := agora(venc, venc); err != nil {
				return err
			}
			return renovacao(somarMeses(venc, mesesDoCiclo(c.ciclo), venc.Day()))
		}
		proxima, err := s.proximaAberta(ctx, tx, a)
		if err != nil {
			return err
		}
		d := s.decidir(a, c, proxima)
		switch d.como {
		case valeJa:
			o.ValeAgora = true
			if a.Proximo == nil || a.InicioPeriodo == nil {
				return nil
			}
			if err := agora(*a.InicioPeriodo, s.primeiroVencimento(e)); err != nil {
				return err
			}
			return renovacao(somarMeses(*a.InicioPeriodo, mesesDoCiclo(c.ciclo), a.DiaCiclo))
		case ampliacao:
			o.ValeAgora = true
			if d.proporcional.IsPositive() {
				o.ValorAgora, o.VencimentoAgora = d.proporcional.StringFixed(2), data(diaUtil(s.hoje().AddDate(0, 0, prazoProporcionalDias)))
			}
		case semMudanca:
			o.ValeAgora = true
		}
		comp := d.valeEm
		if comp.IsZero() && a.Proximo != nil {
			comp = *a.Proximo
		}
		if comp.IsZero() {
			return nil
		}
		return renovacao(comp)
	})
	return o, err
}

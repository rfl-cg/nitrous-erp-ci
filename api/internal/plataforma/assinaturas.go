package plataforma

// CD-32: «Assinaturas e pagamentos». As listas e os números são lidos direto das tabelas da cobrança (papel sys); tudo o que muda
// dinheiro, acesso ou o provedor passa pelo motor (internal/mensalidades). Toda ação de dinheiro exige o dono, o código do aplicativo,
// o motivo e grava a auditoria na mesma transação. Cortesia é a liberação manual que já existe; troca de plano é a ação de empresas que
// já existe. Nada aqui entra no MCP.

import (
	"context"
	"errors"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"nitrous/api/internal/mensalidades"
	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/br"
	"nitrous/api/internal/platform/db"
	"nitrous/api/internal/platform/httpapi"
)

// ProvaDono é o que toda ação de dinheiro pede: o motivo e o código do aplicativo.
type ProvaDono struct {
	Motivo             string `json:"motivo" maxLength:"300"`
	CodigoAutenticador string `json:"codigo_autenticador" maxLength:"12" doc:"Código do aplicativo autenticador"`
}

const msgCodigoCobranca = "Informe o código do aplicativo autenticador para confirmar a ação."

// MensalidadeLinha é uma assinatura na lista, com a fatura que está em cobrança (a mais antiga em aberto, ou a última).
type MensalidadeLinha struct {
	EmpresaID       uuid.UUID `json:"empresa_id"`
	Empresa         string    `json:"empresa"`
	Plano           string    `json:"plano"`
	PlanoNome       string    `json:"plano_nome"`
	Ciclo           string    `json:"ciclo" enum:"mensal,anual"`
	Assinatura      string    `json:"assinatura" enum:"aguardando,ativa,cancelada"`
	SomenteConsulta bool      `json:"somente_consulta"`
	CancelaNoFim    bool      `json:"cancela_no_fim"`
	Divergencia     bool      `json:"divergencia" doc:"Alguma fatura difere do que o provedor informa"`
	FaturaID        string    `json:"fatura_id,omitempty"`
	Estado          string    `json:"estado,omitempty" enum:"a_enviar,aberta,paga,vencida,cancelada,estornada,isenta,contestada"`
	Valor           string    `json:"valor,omitempty"`
	Vencimento      string    `json:"vencimento,omitempty"`
	Forma           string    `json:"forma,omitempty"`
	Link            string    `json:"link,omitempty"`
	DiasAtraso      int       `json:"dias_atraso,omitempty"`
	NotaSituacao    string    `json:"nota_situacao,omitempty" enum:"pendente,rascunho,emitida,erro"`
}

// AssinaturaDetalhe é a ficha da assinatura de uma empresa.
type AssinaturaDetalhe struct {
	Linha              MensalidadeLinha                   `json:"linha"`
	Valor              string                             `json:"valor" doc:"Plano e adicionais por ciclo, sem desconto"`
	ValorProximo       string                             `json:"valor_proximo,omitempty" doc:"Próxima fatura, com cupom e desconto"`
	Adicionais         []mensalidades.AdicionalAssinatura `json:"adicionais"`
	ProximoVencimento  string                             `json:"proximo_vencimento,omitempty"`
	PagoAte            string                             `json:"pago_ate,omitempty"`
	DescontoPercentual string                             `json:"desconto_percentual,omitempty"`
	DescontoValor      string                             `json:"desconto_valor,omitempty"`
	DescontoAte        string                             `json:"desconto_ate,omitempty"`
	CancelamentoMotivo string                             `json:"cancelamento_motivo,omitempty"`
	Isenta             bool                               `json:"isenta"`
	Faturas            []FaturaConsole                    `json:"faturas"`
}

// FaturaConsole é a fatura com a divergência da conciliação, que a empresa não vê.
type FaturaConsole struct {
	mensalidades.FaturaMensalidade
	Divergencia string `json:"divergencia,omitempty"`
}

// dataTexto é a data de calendário em AAAA-MM-DD; nil vira vazio.
func dataTexto(t *time.Time) string {
	if t == nil {
		return ""
	}
	return t.Format(br.LayoutData)
}

// linhaDe é a consulta da lista: a assinatura e a fatura em cobrança. $1 é hoje.
const linhaDe = `FROM plataforma_assinaturas a
	JOIN app_console_tenants() t ON t.id = a.empresa_id
	LEFT JOIN plataforma_planos p ON p.codigo = a.plano
	LEFT JOIN LATERAL (SELECT f.* FROM plataforma_faturas f WHERE f.empresa_id = a.empresa_id AND f.estado <> 'cancelada'
		ORDER BY (f.estado IN ('a_enviar', 'aberta', 'vencida')) DESC,
			CASE WHEN f.estado IN ('a_enviar', 'aberta', 'vencida') THEN f.vencimento END ASC, f.vencimento DESC, f.id LIMIT 1) f ON true `

const colunasLinha = `a.empresa_id, t.nome, a.plano, coalesce(p.nome, a.plano), a.ciclo, a.estado, a.restrita_desde IS NOT NULL, a.cancela_no_fim,
	EXISTS (SELECT 1 FROM plataforma_faturas d WHERE d.empresa_id = a.empresa_id AND d.divergencia <> ''),
	coalesce(f.id::text, ''), coalesce(f.estado, ''), coalesce(f.valor::text, ''), f.vencimento, coalesce(f.forma, ''), coalesce(f.link, ''),
	coalesce(f.nota_situacao, ''), CASE WHEN f.estado IN ('a_enviar', 'aberta', 'vencida') AND f.vencimento < $1::date THEN $1::date - f.vencimento ELSE 0 END`

func lerLinha(r pgx.CollectableRow) (MensalidadeLinha, error) {
	var l MensalidadeLinha
	var venc *time.Time
	err := r.Scan(&l.EmpresaID, &l.Empresa, &l.Plano, &l.PlanoNome, &l.Ciclo, &l.Assinatura, &l.SomenteConsulta, &l.CancelaNoFim, &l.Divergencia,
		&l.FaturaID, &l.Estado, &l.Valor, &venc, &l.Forma, &l.Link, &l.NotaSituacao, &l.DiasAtraso)
	l.Vencimento = dataTexto(venc)
	return l, err
}

func (s *Service) hojeBrasilia() time.Time { return br.DiaEmBrasilia(s.Now()) }

// Assinaturas lista as mensalidades. filtro: vazio (todas), atraso ou a_vencer.
func (s *Service) Assinaturas(ctx context.Context, filtro, busca string, pagina, porPagina int) (out httpapi.Page[MensalidadeLinha], err error) {
	out.Items = []MensalidadeLinha{}
	d, err := s.Dono(ctx)
	if err != nil {
		return out, err
	}
	jan := db.NovaJanela(pagina, porPagina, 25, 200)
	c := db.NovasCondicoes()
	c.Add(`?::date IS NOT NULL`, s.hojeBrasilia()) // $1 é hoje: as colunas e os filtros o usam
	switch filtro {
	case "atraso":
		c.Onde = append(c.Onde, `EXISTS (SELECT 1 FROM plataforma_faturas x WHERE x.empresa_id = a.empresa_id AND x.estado IN ('a_enviar', 'aberta', 'vencida') AND x.vencimento < $1::date)`)
	case "a_vencer":
		c.Onde = append(c.Onde, `EXISTS (SELECT 1 FROM plataforma_faturas x WHERE x.empresa_id = a.empresa_id AND x.estado IN ('a_enviar', 'aberta') AND x.vencimento >= $1::date)`)
	}
	if busca = trim(busca); busca != "" {
		c.Add(`t.nome ILIKE '%' || ? || '%'`, busca)
	}
	err = s.db.SysTx(ctx, func(tx pgx.Tx) error {
		// x:ok sql: condições constantes; os valores vão como parâmetros e o LIMIT/OFFSET é inteiro da Janela
		if err := tx.QueryRow(ctx, `SELECT count(*)::int `+linhaDe+c.Clausula(), c.Args...).Scan(&out.Total); err != nil {
			return err
		}
		rows, err := tx.Query(ctx, `SELECT `+colunasLinha+` `+linhaDe+c.Clausula()+`
			ORDER BY (f.estado IN ('a_enviar', 'aberta', 'vencida') AND f.vencimento < $1::date) DESC NULLS LAST, f.vencimento DESC NULLS LAST, t.nome, a.empresa_id`+jan.SQL(), c.Args...)
		if err != nil {
			return err
		}
		out.Items, err = pgx.CollectRows(rows, lerLinha)
		return err
	})
	out.Page, out.PerPage = jan.Page, jan.Per
	if err == nil {
		s.auditarLeitura(ctx, d, "assinaturas")
	}
	return out, err
}

// Assinatura é a ficha da assinatura: dados, desconto e as últimas 36 faturas.
func (s *Service) Assinatura(ctx context.Context, empresa uuid.UUID) (AssinaturaDetalhe, error) {
	d, err := s.Dono(ctx)
	if err != nil {
		return AssinaturaDetalhe{}, err
	}
	o := AssinaturaDetalhe{Adicionais: []mensalidades.AdicionalAssinatura{}, Faturas: []FaturaConsole{}}
	hoje := s.hojeBrasilia()
	err = s.db.SysTx(ctx, func(tx pgx.Tx) error {
		rows, err := tx.Query(ctx, `SELECT `+colunasLinha+` `+linhaDe+`WHERE a.empresa_id = $2`, hoje, empresa)
		if err != nil {
			return err
		}
		if o.Linha, err = pgx.CollectExactlyOneRow(rows, lerLinha); errors.Is(err, pgx.ErrNoRows) {
			return apperr.NotFound("Assinatura")
		} else if err != nil {
			return err
		}
		var prox, pago, descAte *time.Time
		if err := tx.QueryRow(ctx, `SELECT (a.valor + coalesce((SELECT sum((x ->> 'valor')::numeric) FROM jsonb_array_elements(a.adicionais) x), 0))::numeric(12,2)::text,
				a.adicionais, a.proximo_vencimento, a.pago_ate, coalesce(a.desconto_percentual::text, ''), coalesce(a.desconto_valor::text, ''),
				a.desconto_ate, a.cancelamento_motivo,
				a.estado = 'ativa' AND coalesce((SELECT cobranca_status FROM app_console_tenants_cobranca() c WHERE c.id = a.empresa_id), '') = 'nenhuma'
			FROM plataforma_assinaturas a WHERE a.empresa_id = $1`, empresa).
			Scan(&o.Valor, &o.Adicionais, &prox, &pago, &o.DescontoPercentual, &o.DescontoValor, &descAte, &o.CancelamentoMotivo, &o.Isenta); err != nil {
			return err
		}
		o.ProximoVencimento, o.PagoAte, o.DescontoAte = dataTexto(prox), dataTexto(pago), dataTexto(descAte)
		if s.mensalidades != nil && prox != nil && o.Linha.Assinatura == mensalidades.AssinaturaAtiva && !o.Isenta && !o.Linha.CancelaNoFim {
			v, err := s.mensalidades.Competencia(ctx, tx, empresa, dataTexto(prox))
			if err != nil {
				return err
			}
			o.ValorProximo = v.Valor
		}
		rows, err = tx.Query(ctx, `SELECT id, tipo, competencia, periodo_fim, descricao, valor_cheio::text, desconto::text, valor::text, vencimento, estado,
				link, link_boleto, forma, pago_em, estornado::text, estorno_url, coalesce(nota_id::text, ''), nota_situacao, divergencia
			FROM plataforma_faturas WHERE empresa_id = $1 ORDER BY vencimento DESC, criada_em DESC, id LIMIT 36`, empresa)
		if err != nil {
			return err
		}
		o.Faturas, err = pgx.CollectRows(rows, func(r pgx.CollectableRow) (FaturaConsole, error) {
			var f FaturaConsole
			var id uuid.UUID
			var comp, venc time.Time
			var fim *time.Time
			err := r.Scan(&id, &f.Tipo, &comp, &fim, &f.Descricao, &f.ValorCheio, &f.Desconto, &f.Valor, &venc, &f.Estado, &f.Link, &f.LinkBoleto,
				&f.Forma, &f.PagoEm, &f.Estornado, &f.EstornoURL, &f.NotaID, &f.NotaSituacao, &f.Divergencia)
			f.ID, f.Competencia, f.Vencimento, f.PeriodoFim = id.String(), comp.Format(br.LayoutData), venc.Format(br.LayoutData), dataTexto(fim)
			return f, err
		})
		return err
	})
	if err != nil {
		return AssinaturaDetalhe{}, err
	}
	s.auditarLeituraDe(ctx, d, "assinatura", empresa, nil)
	return o, nil
}

// ---------- ações ----------

// ato é o dono já conferido, com o motivo e o código do aplicativo provados, pronto para o motor. Ordem: dono, cobrança ligada, motivo e,
// por último, o código (de uso único), para um erro simples não o gastar.
func (s *Service) ato(ctx context.Context, p ProvaDono, acao Acao, exigeLigada bool) (Dono, mensalidades.Ato, error) {
	d, err := s.Dono(ctx)
	if err != nil {
		return d, mensalidades.Ato{}, err
	}
	if s.mensalidades == nil || (exigeLigada && !s.mensalidades.Ligada()) {
		return d, mensalidades.Ato{}, apperr.Conflict("A cobrança das mensalidades não está ativada.")
	}
	motivo, err := motivoObrigatorio(p.Motivo)
	if err != nil {
		return d, mensalidades.Ato{}, err
	}
	if err := s.provarCodigo(ctx, p.CodigoAutenticador, msgCodigoCobranca); err != nil {
		return d, mensalidades.Ato{}, err
	}
	acao.Motivo = motivo
	return d, mensalidades.Ato{Quem: d.UserID, Motivo: motivo, Auditar: func(ctx context.Context, tx pgx.Tx) error {
		return s.auditarTx(ctx, tx, d, acao)
	}}, nil
}

// nomeDaEmpresa é o alvo da auditoria.
func (s *Service) nomeDaEmpresa(ctx context.Context, id uuid.UUID) (nome string, err error) {
	if _, err := s.Dono(ctx); err != nil {
		return "", err
	}
	err = s.db.SysTx(ctx, func(tx pgx.Tx) error {
		e := tx.QueryRow(ctx, `SELECT nome FROM app_console_tenants() WHERE id = $1`, id).Scan(&nome)
		if errors.Is(e, pgx.ErrNoRows) {
			return apperr.NotFound("Empresa")
		}
		return e
	})
	return nome, err
}

// alvoFatura acha a empresa de uma fatura (para a auditoria).
func (s *Service) alvoFatura(ctx context.Context, id uuid.UUID) (empresa uuid.UUID, nome string, err error) {
	if _, err := s.Dono(ctx); err != nil {
		return empresa, "", err
	}
	err = s.db.SysTx(ctx, func(tx pgx.Tx) error {
		e := tx.QueryRow(ctx, `SELECT f.empresa_id, t.nome FROM plataforma_faturas f JOIN app_console_tenants() t ON t.id = f.empresa_id WHERE f.id = $1`, id).Scan(&empresa, &nome)
		if errors.Is(e, pgx.ErrNoRows) {
			return apperr.NotFound("Fatura")
		}
		return e
	})
	return empresa, nome, err
}

func acaoDaEmpresa(nome string, id uuid.UUID, empresa string, dados any) Acao {
	return Acao{Nome: nome, AlvoTipo: "empresa", EmpresaID: id, AlvoNome: empresa, Dados: dados}
}

// NovaCobrancaEntrada é a fatura avulsa do console.
type NovaCobrancaEntrada struct {
	mensalidades.NovaFaturaAvulsa
	ProvaDono
}

// NovaCobranca cria uma fatura avulsa para uma empresa com assinatura.
func (s *Service) NovaCobranca(ctx context.Context, in NovaCobrancaEntrada) (mensalidades.FaturaMensalidade, error) {
	var out mensalidades.FaturaMensalidade
	empresa, err := uuid.Parse(in.Empresa)
	if err != nil {
		return out, apperr.Invalid(map[string]string{"empresa": "Escolha uma empresa."})
	}
	nome, err := s.nomeDaEmpresa(ctx, empresa)
	if err != nil {
		return out, err
	}
	_, ato, err := s.ato(ctx, in.ProvaDono, acaoDaEmpresa("cobranca.avulsa", empresa, nome,
		map[string]any{"valor": in.Valor, "vencimento": in.Vencimento, "descricao": in.Descricao}), true)
	if err != nil {
		return out, err
	}
	return s.mensalidades.Avulsa(ctx, in.NovaFaturaAvulsa, ato)
}

// AcaoFatura é reenviar, cancelar ou estornar.
func (s *Service) AcaoFatura(ctx context.Context, id uuid.UUID, acao string, p ProvaDono, valor string) (mensalidades.EstornoMensalidade, error) {
	var out mensalidades.EstornoMensalidade
	empresa, nome, err := s.alvoFatura(ctx, id)
	if err != nil {
		return out, err
	}
	dados := map[string]any{"fatura": id}
	if valor != "" {
		dados["valor"] = valor
	}
	_, ato, err := s.ato(ctx, p, acaoDaEmpresa("cobranca."+acao, empresa, nome, dados), true)
	if err != nil {
		return out, err
	}
	switch acao {
	case "reenviar":
		out.Fatura, err = s.mensalidades.Reenviar(ctx, id, ato)
	case "cancelar":
		out.Fatura, err = s.mensalidades.CancelarFatura(ctx, id, ato)
	default:
		out, err = s.mensalidades.Estornar(ctx, id, mensalidades.EntradaEstornoMensalidade{Valor: valor}, ato)
	}
	return out, err
}

// DescontoEntrada é o desconto do dono; percentual e valor vazios retiram.
type DescontoEntrada struct {
	mensalidades.DescontoAssinatura
	ProvaDono
}

// DarDesconto grava o desconto das próximas faturas.
func (s *Service) DarDesconto(ctx context.Context, empresa uuid.UUID, in DescontoEntrada) (AssinaturaDetalhe, error) {
	nome, err := s.nomeDaEmpresa(ctx, empresa)
	if err != nil {
		return AssinaturaDetalhe{}, err
	}
	_, ato, err := s.ato(ctx, in.ProvaDono, acaoDaEmpresa("cobranca.desconto", empresa, nome, in.DescontoAssinatura), true)
	if err != nil {
		return AssinaturaDetalhe{}, err
	}
	if err := s.mensalidades.DarDesconto(ctx, empresa, in.DescontoAssinatura, ato); err != nil {
		return AssinaturaDetalhe{}, err
	}
	return s.Assinatura(ctx, empresa)
}

// ConferirCobranca concilia as faturas da empresa com o provedor.
func (s *Service) ConferirCobranca(ctx context.Context, empresa uuid.UUID, p ProvaDono) (mensalidades.ConferenciaCobranca, error) {
	var out mensalidades.ConferenciaCobranca
	nome, err := s.nomeDaEmpresa(ctx, empresa)
	if err != nil {
		return out, err
	}
	_, ato, err := s.ato(ctx, p, acaoDaEmpresa("cobranca.conferir", empresa, nome, nil), true)
	if err != nil {
		return out, err
	}
	return s.mensalidades.Conferir(ctx, empresa, ato)
}

// ComCortesia liga a liberação manual de serviços que já existe (o pacote liberacao importa este; a ligação é na montagem).
func (s *Service) ComCortesia(f func(ctx context.Context, empresa uuid.UUID, servico string, ate *time.Time, motivo string) error) *Service {
	s.cortesia = f
	return s
}

// CortesiaEntrada libera um serviço (ou todos, «*») sem cobrar.
type CortesiaEntrada struct {
	Servico string `json:"servico" minLength:"1" maxLength:"32" doc:"Código do serviço, ou * para todos"`
	Ate     string `json:"ate,omitempty" required:"false" format:"date" doc:"Último dia; vazio: sem prazo"`
	ProvaDono
}

// Cortesia concede a liberação manual e reavalia a cobrança (todos os serviços liberados deixam a empresa isenta).
func (s *Service) Cortesia(ctx context.Context, empresa uuid.UUID, in CortesiaEntrada) (AssinaturaDetalhe, error) {
	var ate *time.Time
	if in.Ate != "" {
		t, err := time.Parse(br.LayoutData, in.Ate)
		if err != nil || t.Before(s.hojeBrasilia()) {
			return AssinaturaDetalhe{}, apperr.Invalid(map[string]string{"ate": "Informe uma data de hoje em diante."})
		}
		fim := br.FimDoDia(t.Add(12 * time.Hour)) // o último dia escolhido vale inteiro, em Brasília
		ate = &fim
	}
	if _, err := s.nomeDaEmpresa(ctx, empresa); err != nil {
		return AssinaturaDetalhe{}, err
	}
	// a auditoria é a da própria liberação («liberacao.conceder»)
	if _, _, err := s.ato(ctx, in.ProvaDono, Acao{}, false); err != nil {
		return AssinaturaDetalhe{}, err
	}
	if s.cortesia == nil {
		return AssinaturaDetalhe{}, errors.New("console: liberação de serviços não ligada")
	}
	if err := s.cortesia(ctx, empresa, in.Servico, ate, trim(in.Motivo)); err != nil {
		return AssinaturaDetalhe{}, err
	}
	if err := s.mensalidades.Reavaliar(ctx, empresa); err != nil {
		return AssinaturaDetalhe{}, err
	}
	return s.Assinatura(ctx, empresa)
}

// TrocaPlanoEntrada é o plano novo da empresa.
type TrocaPlanoEntrada struct {
	Plano string `json:"plano" minLength:"1" maxLength:"32"`
	ProvaDono
}

// TrocarPlano usa a ação de empresas que já existe (com a auditoria dela) e reavalia a cobrança.
func (s *Service) TrocarPlano(ctx context.Context, empresa uuid.UUID, in TrocaPlanoEntrada) (AssinaturaDetalhe, error) {
	if _, err := s.nomeDaEmpresa(ctx, empresa); err != nil {
		return AssinaturaDetalhe{}, err
	}
	if _, _, err := s.ato(ctx, in.ProvaDono, Acao{}, false); err != nil {
		return AssinaturaDetalhe{}, err
	}
	if _, err := s.AplicarAcao(ctx, empresa, AcaoEmpresaEntrada{Acao: "mudar_plano", Plano: in.Plano, Motivo: trim(in.Motivo)}); err != nil {
		return AssinaturaDetalhe{}, err
	}
	if err := s.mensalidades.Reavaliar(ctx, empresa); err != nil {
		return AssinaturaDetalhe{}, err
	}
	return s.Assinatura(ctx, empresa)
}

// ---------- estado e régua ----------

// EstadoDaCobranca é a faixa de estado e a régua.
type EstadoDaCobranca struct {
	Estado mensalidades.EstadoCobranca `json:"estado"`
	Regua  mensalidades.ReguaCobranca  `json:"regua"`
}

// EstadoCobranca devolve a situação do provedor e a régua vigente.
func (s *Service) EstadoCobranca(ctx context.Context) (EstadoDaCobranca, error) {
	var o EstadoDaCobranca
	if _, err := s.Dono(ctx); err != nil {
		return o, err
	}
	var err error
	if o.Estado, err = s.mensalidades.Estado(ctx); err != nil {
		return o, err
	}
	err = s.db.SysTx(ctx, func(tx pgx.Tx) (e error) { o.Regua, e = s.mensalidades.LerRegua(ctx, tx); return e })
	return o, err
}

// ReguaEntrada muda os dias da régua.
type ReguaEntrada struct {
	mensalidades.ReguaCobranca
	ProvaDono
}

// SalvarRegua grava os dias da régua, com a auditoria na mesma transação.
func (s *Service) SalvarRegua(ctx context.Context, in ReguaEntrada) (EstadoDaCobranca, error) {
	_, ato, err := s.ato(ctx, in.ProvaDono, Acao{Nome: "cobranca.regua", AlvoTipo: "config", AlvoNome: "régua de cobrança", Dados: in.ReguaCobranca}, false)
	if err != nil {
		return EstadoDaCobranca{}, err
	}
	err = s.db.SysTx(ctx, func(tx pgx.Tx) error {
		if err := s.mensalidades.GravarRegua(ctx, tx, in.ReguaCobranca); err != nil {
			return err
		}
		return ato.Auditar(ctx, tx)
	})
	if err != nil {
		return EstadoDaCobranca{}, err
	}
	return s.EstadoCobranca(ctx)
}

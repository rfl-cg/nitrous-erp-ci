package plataforma

// CD-41: gasto com IA, tetos e desligamentos no console do dono. Só contagens e dinheiro: nunca pergunta, resposta, texto de
// avaliação ou nome de pessoa. O que vale na hora é conferido pelo razão (iagasto.Reservar) pela função app_ia_plataforma().

import (
	"cmp"
	"context"
	"math"
	"slices"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"nitrous/api/internal/iagasto"
	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/br"
	"nitrous/api/internal/platform/db"
)

// funcoesIA são as funções que o razão controla, com o nome da tela, na ordem da tela. O monitor de preços não está aqui: ele não
// passa pelo razão, então um desligamento dele não teria efeito.
var funcoesIA = []struct{ codigo, nome string }{
	{iagasto.OrigemAssistente, "Assistente"},
	{iagasto.OrigemAtendimento, "Atendimento no WhatsApp"},
	{iagasto.OrigemLerPedido, "Leitura de pedido por foto ou PDF"},
	{iagasto.OrigemVoz, "Transcrição de voz"},
	{iagasto.OrigemResumo, "Resumo diário"},
	{iagasto.OrigemFachada, "Leitura de foto de fachada"},
}

const diasIA = 14

type IAFuncaoGasto struct {
	Codigo      string  `json:"codigo"`
	Nome        string  `json:"nome"`
	MesUSD      float64 `json:"mes_usd"`
	Chamadas    int     `json:"chamadas"`
	Parada      bool    `json:"parada"`
	Controlavel bool    `json:"controlavel" doc:"Passa pelo controle de gasto, então pode ser desativada"`
}

type IAModeloGasto struct {
	Modelo   string  `json:"modelo" doc:"Vazio quando o provedor não informou o modelo"`
	MesUSD   float64 `json:"mes_usd"`
	Chamadas int     `json:"chamadas"`
}

type IAEmpresaMes struct {
	EmpresaID      uuid.UUID `json:"empresa_id"`
	Empresa        string    `json:"empresa"`
	MesUSD         float64   `json:"mes_usd"`
	TetoEmpresaUSD float64   `json:"teto_empresa_usd" doc:"Teto diário configurado pela própria empresa"`
	TetoSistemaUSD *float64  `json:"teto_sistema_usd,omitempty" doc:"Teto diário definido no console; ausente = sem teto do sistema"`
	TetoValidoUSD  float64   `json:"teto_valido_usd" doc:"O menor dos dois"`
	Versao         int       `json:"versao"`
}

type IADiaFuncoes struct {
	Dia     string             `json:"dia"`
	Funcoes map[string]float64 `json:"funcoes" doc:"Gasto em US$ por código de função"`
}

type IALimiteGeral struct {
	TetoMensalUSD  *float64 `json:"teto_mensal_usd,omitempty" doc:"Ausente = sem teto"`
	ParadaTotal    bool     `json:"parada_total"`
	FuncoesParadas []string `json:"funcoes_paradas"`
	Versao         int      `json:"versao"`
}

type IAConsumo struct {
	Mes              string          `json:"mes" doc:"AAAA-MM, no fuso de Brasília"`
	GastoMesUSD      float64         `json:"gasto_mes_usd"`
	PrevisaoUSD      *float64        `json:"previsao_usd,omitempty" doc:"Gasto do mês no ritmo atual; só a partir do dia 3"`
	Chamadas         int             `json:"chamadas" doc:"Respostas recebidas do provedor no mês"`
	CustoRespostaUSD *float64        `json:"custo_resposta_usd,omitempty"`
	Avaliadas        int             `json:"avaliadas"`
	AprovadasPct     *int            `json:"aprovadas_pct,omitempty" doc:"Avaliações positivas sobre as avaliadas no mês"`
	Limites          IALimiteGeral   `json:"limites"`
	Funcoes          []IAFuncaoGasto `json:"funcoes"`
	Modelos          []IAModeloGasto `json:"modelos"`
	Empresas         []IAEmpresaMes  `json:"empresas"`
	PorDia           []IADiaFuncoes  `json:"por_dia"`
}

// usdMicro converte US$ em micro-dólares.
func usdMicro(v float64) int64 { return int64(math.Round(v * 1e6)) }

func usdPtr(micro *int64) *float64 {
	if micro == nil {
		return nil
	}
	v := usd(*micro)
	return &v
}

func lerLimiteGeral(ctx context.Context, tx pgx.Tx, trava string) (l IALimiteGeral, teto *int64, err error) {
	l.FuncoesParadas = []string{}
	_, err = db.Opcional(tx.QueryRow(ctx, `SELECT teto_mensal_microusd, parada_total, funcoes_paradas, versao FROM plataforma_ia_limites WHERE empresa_id IS NULL`+trava), // x:ok sql: só o sufixo FOR UPDATE, constante do código
		&teto, &l.ParadaTotal, &l.FuncoesParadas, &l.Versao)
	l.TetoMensalUSD = usdPtr(teto)
	return l, teto, err
}

// IAConsumo é o quadro do mês: total, previsão, função, modelo, empresa, dia a dia e os limites em vigor.
func (s *Service) IAConsumo(ctx context.Context) (IAConsumo, error) {
	if _, err := s.Dono(ctx); err != nil {
		return IAConsumo{}, err
	}
	agora := s.Now().In(br.Local())
	inicio := time.Date(agora.Year(), agora.Month(), 1, 0, 0, 0, 0, br.Local())
	hoje := time.Date(agora.Year(), agora.Month(), agora.Day(), 0, 0, 0, 0, br.Local())
	primeiroDia := hoje.AddDate(0, 0, -(diasIA - 1))
	desde := inicio
	if primeiroDia.Before(desde) {
		desde = primeiroDia
	}
	out := IAConsumo{Mes: agora.Format("2006-01"), Funcoes: []IAFuncaoGasto{}, Modelos: []IAModeloGasto{}, Empresas: []IAEmpresaMes{}, PorDia: []IADiaFuncoes{}}
	for i := 0; i < diasIA; i++ {
		out.PorDia = append(out.PorDia, IADiaFuncoes{Dia: primeiroDia.AddDate(0, 0, i).Format(time.DateOnly), Funcoes: map[string]float64{}})
	}
	type soma struct {
		micro    int64
		chamadas int
	}
	porFuncao, porModelo, porEmpresa := map[string]soma{}, map[string]soma{}, map[uuid.UUID]int64{}
	porDia := map[string]map[string]int64{}
	var mes int64
	err := s.db.SysTx(ctx, func(tx pgx.Tx) error {
		rows, err := tx.Query(ctx, `SELECT to_char(dia, 'YYYY-MM-DD'), tenant_id, origem, coalesce(modelo, ''), sum(custo_microusd)::bigint, count(*)::int
			FROM app_console_ia_gastos() WHERE estado = 'liquidado' AND dia >= $1::date AND dia <= $2::date GROUP BY dia, tenant_id, origem, modelo`,
			desde.Format(time.DateOnly), hoje.Format(time.DateOnly))
		if err != nil {
			return err
		}
		var dia, origem, modelo string
		var empresa uuid.UUID
		var micro int64
		var n int
		if _, err := pgx.ForEachRow(rows, []any{&dia, &empresa, &origem, &modelo, &micro, &n}, func() error {
			if porDia[dia] == nil {
				porDia[dia] = map[string]int64{}
			}
			porDia[dia][origem] += micro
			if dia < inicio.Format(time.DateOnly) {
				return nil
			}
			mes += micro
			out.Chamadas += n
			f, m := porFuncao[origem], porModelo[modelo]
			porFuncao[origem] = soma{f.micro + micro, f.chamadas + n}
			porModelo[modelo] = soma{m.micro + micro, m.chamadas + n}
			porEmpresa[empresa] += micro
			return nil
		}); err != nil {
			return err
		}

		if out.Limites, _, err = lerLimiteGeral(ctx, tx, ""); err != nil {
			return err
		}

		ee, err := tx.Query(ctx, `SELECT t.id, t.nome, coalesce(c.teto_diario_microusd, $1), l.teto_diario_microusd, coalesce(l.versao, 0)
			FROM app_console_tenants() t LEFT JOIN app_console_ia_config() c ON c.tenant_id = t.id LEFT JOIN plataforma_ia_limites l ON l.empresa_id = t.id`, iagasto.TetoPadraoMicroUSD)
		if err != nil {
			return err
		}
		var e IAEmpresaMes
		var proprio int64
		var sistema *int64
		if _, err := pgx.ForEachRow(ee, []any{&e.EmpresaID, &e.Empresa, &proprio, &sistema, &e.Versao}, func() error {
			x := e
			x.MesUSD, x.TetoEmpresaUSD, x.TetoSistemaUSD, x.TetoValidoUSD = usd(porEmpresa[x.EmpresaID]), usd(proprio), usdPtr(sistema), usd(proprio)
			if sistema != nil && *sistema < proprio {
				x.TetoValidoUSD = usd(*sistema)
			}
			out.Empresas = append(out.Empresas, x)
			return nil
		}); err != nil {
			return err
		}

		var positivas, avaliadas int
		if err := tx.QueryRow(ctx, `SELECT positivas::int, avaliadas::int FROM app_console_ia_feedback($1)`, inicio).Scan(&positivas, &avaliadas); err != nil {
			return err
		}
		out.Avaliadas = avaliadas
		if avaliadas > 0 {
			p := int(math.Round(float64(positivas) * 100 / float64(avaliadas)))
			out.AprovadasPct = &p
		}
		return nil
	})
	if err != nil {
		return out, err
	}
	out.GastoMesUSD = usd(mes)
	if d := agora.Day(); d >= 3 {
		noMes := inicio.AddDate(0, 1, -1).Day()
		v := usd(mes) / float64(d) * float64(noMes)
		out.PrevisaoUSD = &v
	}
	if out.Chamadas > 0 {
		v := usd(mes) / float64(out.Chamadas)
		out.CustoRespostaUSD = &v
	}
	conhecidas := map[string]bool{}
	for _, f := range funcoesIA {
		conhecidas[f.codigo] = true
		out.Funcoes = append(out.Funcoes, IAFuncaoGasto{Codigo: f.codigo, Nome: f.nome, MesUSD: usd(porFuncao[f.codigo].micro),
			Chamadas: porFuncao[f.codigo].chamadas, Parada: slices.Contains(out.Limites.FuncoesParadas, f.codigo), Controlavel: true})
	}
	// gasto de uma origem que não está na lista (hoje só o monitor de preços, se um dia entrar no razão) nunca some do total
	for origem, v := range porFuncao {
		if !conhecidas[origem] {
			nome := "Outra função"
			if origem == iagasto.OrigemMonitor {
				nome = "Monitor de preços"
			}
			out.Funcoes = append(out.Funcoes, IAFuncaoGasto{Codigo: origem, Nome: nome, MesUSD: usd(v.micro), Chamadas: v.chamadas})
		}
	}
	for m, v := range porModelo {
		out.Modelos = append(out.Modelos, IAModeloGasto{Modelo: m, MesUSD: usd(v.micro), Chamadas: v.chamadas})
	}
	slices.SortFunc(out.Modelos, func(a, b IAModeloGasto) int {
		return cmp.Or(cmp.Compare(b.MesUSD, a.MesUSD), strings.Compare(a.Modelo, b.Modelo))
	})
	slices.SortFunc(out.Empresas, func(a, b IAEmpresaMes) int {
		return cmp.Or(cmp.Compare(b.MesUSD, a.MesUSD), strings.Compare(strings.ToLower(a.Empresa), strings.ToLower(b.Empresa)), strings.Compare(a.EmpresaID.String(), b.EmpresaID.String()))
	})
	for i := range out.PorDia {
		for origem, v := range porDia[out.PorDia[i].Dia] {
			out.PorDia[i].Funcoes[origem] = usd(v)
		}
	}
	return out, nil
}

// ---------- tetos e desligamentos ----------

const maxTetoUSD = 1_000_000

const msgIAOutraTela = "Estes limites foram alterados em outra tela. Atualize a página e tente novamente."

type IALimiteGeralEntrada struct {
	TetoMensalUSD  *float64 `json:"teto_mensal_usd,omitempty" nullable:"true" minimum:"0" maximum:"1000000" doc:"Ausente ou nulo = sem teto"`
	ParadaTotal    bool     `json:"parada_total"`
	FuncoesParadas []string `json:"funcoes_paradas,omitempty" nullable:"true" maxItems:"20"`
	Versao         int      `json:"versao" minimum:"0" doc:"A versão lida na tela"`
	Motivo         string   `json:"motivo" maxLength:"300"`
}

type IALimiteEmpresaEntrada struct {
	TetoDiarioUSD *float64 `json:"teto_diario_usd,omitempty" nullable:"true" minimum:"0" maximum:"1000000" doc:"Ausente ou nulo = sem teto do sistema"`
	Versao        int      `json:"versao" minimum:"0" doc:"A versão lida na tela (0 = ainda sem teto gravado)"`
	Motivo        string   `json:"motivo" maxLength:"300"`
}

func igualMicro(a, b *int64) bool { return (a == nil) == (b == nil) && (a == nil || *a == *b) }

func microDe(v *float64, f apperr.Fields, campo string) *int64 {
	if v == nil {
		return nil
	}
	if *v < 0 || *v > maxTetoUSD || math.IsNaN(*v) {
		f.Add(campo, "O teto vai de zero a US$ 1.000.000,00.")
		return nil
	}
	m := usdMicro(*v)
	return &m
}

// SalvarIAGeral grava o teto mensal, o «parar toda a IA» e as funções paradas. Pedido igual ao que já vale não grava nem audita
// (reenvio); pedido com versão antiga responde 409.
func (s *Service) SalvarIAGeral(ctx context.Context, in IALimiteGeralEntrada) (IAConsumo, error) {
	d, err := s.Dono(ctx)
	if err != nil {
		return IAConsumo{}, err
	}
	f := apperr.Fields{}
	motivo := exigirMotivo(f, in.Motivo)
	teto := microDe(in.TetoMensalUSD, f, "teto_mensal_usd")
	paradas := []string{}
	for _, x := range funcoesIA {
		if slices.Contains(in.FuncoesParadas, x.codigo) {
			paradas = append(paradas, x.codigo)
		}
	}
	for _, c := range in.FuncoesParadas {
		if !slices.Contains(paradas, c) {
			f.Add("funcoes_paradas", "Função de IA desconhecida.")
		}
	}
	if err := f.Err(); err != nil {
		return IAConsumo{}, err
	}
	err = s.db.SysTx(ctx, func(tx pgx.Tx) error {
		atual, tetoAtual, err := lerLimiteGeral(ctx, tx, " FOR UPDATE")
		if err != nil {
			return err
		}
		antes := slices.Clone(atual.FuncoesParadas)
		slices.Sort(antes)
		novas := slices.Clone(paradas)
		slices.Sort(novas)
		if igualMicro(tetoAtual, teto) && atual.ParadaTotal == in.ParadaTotal && slices.Equal(antes, novas) {
			return nil
		}
		if atual.Versao != in.Versao {
			return apperr.Conflict(msgIAOutraTela)
		}
		tag, err := tx.Exec(ctx, `INSERT INTO plataforma_ia_limites AS l (empresa_id, teto_mensal_microusd, parada_total, funcoes_paradas) VALUES (NULL, $1, $2, $3)
			ON CONFLICT (empresa_id) DO UPDATE SET teto_mensal_microusd = EXCLUDED.teto_mensal_microusd, parada_total = EXCLUDED.parada_total,
			funcoes_paradas = EXCLUDED.funcoes_paradas, versao = l.versao + 1, atualizado_em = now() WHERE l.versao = $4`, teto, in.ParadaTotal, paradas, in.Versao)
		if err != nil {
			return err
		}
		if tag.RowsAffected() != 1 {
			return apperr.Conflict(msgIAOutraTela)
		}
		acao := "ia.limite_geral"
		if in.ParadaTotal != atual.ParadaTotal {
			acao = map[bool]string{true: "ia.parar", false: "ia.retomar"}[in.ParadaTotal]
		}
		return s.auditarTx(ctx, tx, d, Acao{Nome: acao, AlvoTipo: "ia", Motivo: motivo, Dados: map[string]any{
			"teto_mensal_usd": in.TetoMensalUSD, "parada_total": in.ParadaTotal, "funcoes_paradas": paradas}})
	})
	if err != nil {
		return IAConsumo{}, err
	}
	return s.IAConsumo(ctx)
}

// SalvarIAEmpresa grava o teto diário do sistema para uma empresa. A configuração da própria empresa (ia_config) não é alterada.
func (s *Service) SalvarIAEmpresa(ctx context.Context, empresa uuid.UUID, in IALimiteEmpresaEntrada) (IAConsumo, error) {
	d, err := s.Dono(ctx)
	if err != nil {
		return IAConsumo{}, err
	}
	f := apperr.Fields{}
	motivo := exigirMotivo(f, in.Motivo)
	teto := microDe(in.TetoDiarioUSD, f, "teto_diario_usd")
	if err := f.Err(); err != nil {
		return IAConsumo{}, err
	}
	err = s.db.SysTx(ctx, func(tx pgx.Tx) error {
		var nome string
		achou, err := db.Opcional(tx.QueryRow(ctx, `SELECT nome FROM app_console_tenants() WHERE id = $1`, empresa), &nome)
		if err != nil {
			return err
		}
		if !achou {
			return &apperr.Error{Kind: apperr.KindNotFound, Msg: "Empresa não encontrada."}
		}
		var atual *int64
		var versao int
		if _, err := db.Opcional(tx.QueryRow(ctx, `SELECT teto_diario_microusd, versao FROM plataforma_ia_limites WHERE empresa_id = $1 FOR UPDATE`, empresa), &atual, &versao); err != nil {
			return err
		}
		if igualMicro(atual, teto) {
			return nil
		}
		if versao != in.Versao {
			return apperr.Conflict(msgIAOutraTela)
		}
		tag, err := tx.Exec(ctx, `INSERT INTO plataforma_ia_limites AS l (empresa_id, teto_diario_microusd) VALUES ($1, $2)
			ON CONFLICT (empresa_id) DO UPDATE SET teto_diario_microusd = EXCLUDED.teto_diario_microusd, versao = l.versao + 1, atualizado_em = now() WHERE l.versao = $3`,
			empresa, teto, in.Versao)
		if err != nil {
			return err
		}
		if tag.RowsAffected() != 1 {
			return apperr.Conflict(msgIAOutraTela)
		}
		return s.auditarTx(ctx, tx, d, Acao{Nome: "ia.limite_empresa", AlvoTipo: "empresa", EmpresaID: empresa, AlvoNome: nome, Motivo: motivo,
			Dados: map[string]any{"teto_diario_usd": in.TetoDiarioUSD}})
	})
	if err != nil {
		return IAConsumo{}, err
	}
	return s.IAConsumo(ctx)
}

package plataforma

import (
	"context"
	"encoding/json"
	"maps"
	"math"
	"regexp"
	"slices"
	"sort"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/br"
	"nitrous/api/internal/platform/texto"
)

// ---------- Custos e margem (CD-11) ----------
// Os custos são configuração do dono (plataforma_config, chave «custos»), não cobrança ao vivo. O que vem do uso real é o gasto de IA
// (ia_gastos), o espaço (tamanho estimado) e as mensagens enviadas; o resto é rateado e marcado como estimativa.

type CustoFixo struct {
	Chave string  `json:"chave" pattern:"^[a-z0-9_]{2,20}$"`
	Nome  string  `json:"nome" minLength:"2" maxLength:"40"`
	BRL   float64 `json:"brl" minimum:"0" maximum:"1000000" doc:"Reais por mês"`
}

type ConfigCustos struct {
	Fixos       []CustoFixo        `json:"fixos" maxItems:"12"`
	USDBRL      float64            `json:"usd_brl" minimum:"0.1" maximum:"100" doc:"Cotação para converter o gasto de IA (em dólar) em reais"`
	GBBRL       float64            `json:"gb_brl" minimum:"0" maximum:"1000" doc:"Reais por GB por mês de espaço no banco e nos arquivos"`
	MensagemBRL float64            `json:"mensagem_brl" minimum:"0" maximum:"100" doc:"Reais por mensagem de WhatsApp enviada"`
	PlanosBRL   map[string]float64 `json:"planos_brl" doc:"Mensalidade de cada plano em reais (zero = não informada)"`
}

func configPadraoCustos() ConfigCustos {
	return ConfigCustos{USDBRL: 5.5, PlanosBRL: map[string]float64{"essencial": 0, "pro": 0, "plus": 0}}
}

type CustoEmpresa struct {
	EmpresaID    uuid.UUID `json:"empresa_id"`
	Empresa      string    `json:"empresa"`
	Plano        string    `json:"plano"`
	Situacao     string    `json:"situacao"`
	InfraBRL     float64   `json:"infra_brl" doc:"Parte da infraestrutura fixa, dividida por igual entre as empresas ativas e em teste"`
	EspacoBRL    float64   `json:"espaco_brl"`
	IABRL        float64   `json:"ia_brl"`
	MensagensBRL float64   `json:"mensagens_brl"`
	TotalBRL     float64   `json:"total_brl"`
	ReceitaBRL   float64   `json:"receita_brl" doc:"Mensalidade do plano; zero se está em teste ou o preço não foi informado"`
	MargemPct    *float64  `json:"margem_pct,omitempty"`
	EspacoBytes  int64     `json:"espaco_bytes"`
	Mensagens    int       `json:"mensagens"`
	IAUSD        float64   `json:"ia_usd"`
}

type MargemPlano struct {
	Plano      string   `json:"plano"`
	Empresas   int      `json:"empresas_pagantes"`
	PrecoBRL   float64  `json:"preco_brl"`
	ReceitaBRL float64  `json:"receita_brl"`
	CustoBRL   float64  `json:"custo_brl"`
	MargemPct  *float64 `json:"margem_pct,omitempty"`
	Prejuizo   bool     `json:"prejuizo"`
}

type CustosPlataforma struct {
	Mes          string         `json:"mes" doc:"AAAA-MM, do dia 1 até agora"`
	Config       ConfigCustos   `json:"config"`
	Informado    bool           `json:"informado" doc:"Falso enquanto nenhum custo foi informado"`
	FixosBRL     float64        `json:"fixos_brl"`
	IAMesBRL     float64        `json:"ia_mes_brl"`
	IAMesUSD     float64        `json:"ia_mes_usd"`
	EspacoBRL    float64        `json:"espaco_brl"`
	MensagensBRL float64        `json:"mensagens_brl"`
	TotalBRL     float64        `json:"total_brl"`
	ReceitaBRL   float64        `json:"receita_brl"`
	MargemPct    *float64       `json:"margem_pct,omitempty"`
	Empresas     []CustoEmpresa `json:"empresas" doc:"As 25 de maior custo"`
	Planos       []MargemPlano  `json:"planos"`
	Alertas      []Alerta       `json:"alertas"`
	Nota         string         `json:"nota"`
}

func (s *Service) configCustos(ctx context.Context, tx pgx.Tx) (ConfigCustos, error) {
	c := configPadraoCustos()
	var raw string
	err := tx.QueryRow(ctx, `SELECT valor FROM plataforma_config WHERE chave = 'custos'`).Scan(&raw)
	if err == pgx.ErrNoRows {
		return c, nil
	}
	if err != nil {
		return c, err
	}
	if json.Unmarshal([]byte(raw), &c) != nil {
		return configPadraoCustos(), nil
	}
	if c.PlanosBRL == nil {
		c.PlanosBRL = map[string]float64{}
	}
	planos, err := codigosPlanos(ctx, tx)
	if err != nil {
		return c, err
	}
	for _, p := range planos {
		if _, ok := c.PlanosBRL[p]; !ok {
			c.PlanosBRL[p] = 0
		}
	}
	return c, nil
}

func pctMargem(receita, custo float64) *float64 {
	if receita <= 0 {
		return nil
	}
	m := arred1((receita - custo) * 100 / receita)
	return &m
}

func (s *Service) Custos(ctx context.Context) (CustosPlataforma, error) {
	d, err := s.Dono(ctx)
	if err != nil {
		return CustosPlataforma{}, err
	}
	out, err := s.custos(ctx)
	if err != nil {
		return out, err
	}
	s.auditarLeitura(ctx, d, "custos")
	return out, nil
}

func (s *Service) custos(ctx context.Context) (CustosPlataforma, error) {
	brt := s.Now().In(br.Local())
	inicio := br.InicioMes(brt)
	out := CustosPlataforma{Mes: brt.Format("2006-01"), Empresas: []CustoEmpresa{}, Planos: []MargemPlano{}, Alertas: []Alerta{},
		Nota: "Custos fixos e preços dos planos são informados por você; IA, espaço e mensagens vêm do uso real das empresas neste mês. O custo por empresa é uma estimativa."}
	tam := s.tamanhos(ctx)
	type consumo struct {
		ia            int64
		msgs, pedidos int
	}
	cons := map[uuid.UUID]consumo{}
	var info map[uuid.UUID]infoEmpresa
	var planos []string
	err := s.db.SysTx(ctx, func(tx pgx.Tx) error {
		var err error
		if planos, err = codigosPlanos(ctx, tx); err != nil {
			return err
		}
		if out.Config, err = s.configCustos(ctx, tx); err != nil {
			return err
		}
		if info, err = s.infoEmpresas(ctx, tx); err != nil {
			return err
		}
		rows, err := tx.Query(ctx, `SELECT empresa_id, ia_microusd, mensagens, pedidos FROM app_console_consumo_empresas($1)`, inicio)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var id uuid.UUID
			var c consumo
			if err := rows.Scan(&id, &c.ia, &c.msgs, &c.pedidos); err != nil {
				return err
			}
			cons[id] = c
		}
		return rows.Err()
	})
	if err != nil {
		return out, err
	}
	for _, f := range out.Config.Fixos {
		out.FixosBRL += f.BRL
	}
	vivas := 0
	for _, e := range info {
		if e.viva() {
			vivas++
		}
	}
	infraPorEmpresa := 0.0
	if vivas > 0 {
		infraPorEmpresa = out.FixosBRL / float64(vivas)
	}
	porPlano := map[string]*MargemPlano{}
	for _, p := range planos {
		porPlano[p] = &MargemPlano{Plano: p, PrecoBRL: out.Config.PlanosBRL[p]}
	}
	var todas []CustoEmpresa
	for id, e := range info {
		c := cons[id]
		x := CustoEmpresa{EmpresaID: id, Empresa: e.Nome, Plano: e.Plano, Situacao: e.Situacao, EspacoBytes: tam[id], Mensagens: c.msgs, IAUSD: usd(c.ia)}
		if e.viva() {
			x.InfraBRL = infraPorEmpresa
		}
		x.EspacoBRL = float64(x.EspacoBytes) / (1 << 30) * out.Config.GBBRL
		x.IABRL = x.IAUSD * out.Config.USDBRL
		x.MensagensBRL = float64(c.msgs) * out.Config.MensagemBRL
		x.TotalBRL = x.InfraBRL + x.EspacoBRL + x.IABRL + x.MensagensBRL
		if e.Situacao == "ativa" {
			x.ReceitaBRL = out.Config.PlanosBRL[e.Plano]
			x.MargemPct = pctMargem(x.ReceitaBRL, x.TotalBRL)
			if p := porPlano[e.Plano]; p != nil && x.ReceitaBRL > 0 {
				p.Empresas++
				p.ReceitaBRL += x.ReceitaBRL
				p.CustoBRL += x.TotalBRL
			}
		}
		out.IAMesUSD += x.IAUSD
		out.IAMesBRL += x.IABRL
		out.EspacoBRL += x.EspacoBRL
		out.MensagensBRL += x.MensagensBRL
		out.ReceitaBRL += x.ReceitaBRL
		todas = append(todas, x)
	}
	out.TotalBRL = out.FixosBRL + out.IAMesBRL + out.EspacoBRL + out.MensagensBRL
	out.MargemPct = pctMargem(out.ReceitaBRL, out.TotalBRL)
	out.Informado = out.FixosBRL > 0
	sort.Slice(todas, func(i, j int) bool { return todas[i].TotalBRL > todas[j].TotalBRL })
	if len(todas) > 25 {
		todas = todas[:25]
	}
	out.Empresas = append(out.Empresas, todas...)
	for _, p := range planos {
		x := porPlano[p]
		x.MargemPct = pctMargem(x.ReceitaBRL, x.CustoBRL)
		x.Prejuizo = x.Empresas > 0 && x.CustoBRL > x.ReceitaBRL
		out.Planos = append(out.Planos, *x)
		if x.Prejuizo {
			out.Alertas = append(out.Alertas, alertaPlanoPrejuizo(p))
		}
	}
	if !out.Informado {
		out.Alertas = append(out.Alertas, Alerta{Nivel: "info", Area: "empresas", Titulo: "Informe os custos mensais", Detalhe: "Sem os valores de VPS, domínio e demais serviços o custo total e a margem ficam incompletos."})
	}
	return out, nil
}

var reChaveCusto = regexp.MustCompile(`^[a-z0-9_]{2,20}$`)

type CustosEntrada struct {
	Config ConfigCustos `json:"config"`
	Motivo string       `json:"motivo" minLength:"10" maxLength:"300"`
}

func finito(v float64) bool { return !math.IsNaN(v) && !math.IsInf(v, 0) }

func (s *Service) SalvarCustos(ctx context.Context, in CustosEntrada) (CustosPlataforma, error) {
	d, err := s.Dono(ctx)
	if err != nil {
		return CustosPlataforma{}, err
	}
	motivo, err := motivoObrigatorio(in.Motivo)
	if err != nil {
		return CustosPlataforma{}, err
	}
	c := in.Config
	campo := func(nome string, v, max float64) error {
		if !finito(v) || v < 0 || v > max {
			return apperr.Invalid(map[string]string{nome: "Valor fora do permitido."})
		}
		return nil
	}
	if err := campo("usd_brl", c.USDBRL, 100); err != nil {
		return CustosPlataforma{}, err
	}
	if c.USDBRL < 0.1 {
		return CustosPlataforma{}, apperr.Invalid(map[string]string{"usd_brl": "Informe a cotação do dólar."})
	}
	for _, p := range []struct {
		nome string
		v    float64
	}{{"gb_brl", c.GBBRL}, {"mensagem_brl", c.MensagemBRL}} { // ordem fixa: o erro é sempre o do primeiro campo errado (ROB-78)
		if err := campo(p.nome, p.v, 1000); err != nil {
			return CustosPlataforma{}, err
		}
	}
	vistas := map[string]bool{}
	for i := range c.Fixos {
		f := &c.Fixos[i]
		f.Nome = trim(f.Nome)
		if !reChaveCusto.MatchString(f.Chave) || vistas[f.Chave] || len([]rune(f.Nome)) < 2 || len([]rune(f.Nome)) > 40 {
			return CustosPlataforma{}, apperr.Invalid(map[string]string{"fixos": "Cada custo precisa de nome e de uma chave única."})
		}
		vistas[f.Chave] = true
		if err := campo("fixos", f.BRL, 1_000_000); err != nil {
			return CustosPlataforma{}, err
		}
	}
	if len(c.Fixos) > 12 {
		return CustosPlataforma{}, apperr.Invalid(map[string]string{"fixos": "No máximo 12 custos."})
	}
	var catalogo []string
	if err := s.db.SysTx(ctx, func(tx pgx.Tx) error {
		var err error
		catalogo, err = codigosPlanos(ctx, tx)
		return err
	}); err != nil {
		return CustosPlataforma{}, err
	}
	planos := map[string]float64{}
	for _, p := range catalogo {
		v := c.PlanosBRL[p]
		if err := campo("planos_brl", v, 1_000_000); err != nil {
			return CustosPlataforma{}, err
		}
		planos[p] = v
	}
	for _, p := range slices.Sorted(maps.Keys(c.PlanosBRL)) { // ordem fixa: o erro é sempre o do menor nome desconhecido (ROB-78)
		if !slices.Contains(catalogo, p) {
			return CustosPlataforma{}, apperr.Invalid(map[string]string{"planos_brl": "Plano desconhecido: " + p})
		}
	}
	c.PlanosBRL = planos
	if c.Fixos == nil {
		c.Fixos = []CustoFixo{}
	}
	raw, _ := json.Marshal(c)
	err = s.db.SysTx(ctx, func(tx pgx.Tx) error {
		antes, err := s.configCustos(ctx, tx)
		if err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `INSERT INTO plataforma_config (chave, valor) VALUES ('custos', $1) ON CONFLICT (chave) DO UPDATE SET valor = EXCLUDED.valor, atualizado_em = now()`, string(raw)); err != nil {
			return err
		}
		return s.auditarTx(ctx, tx, d, Acao{Nome: "config.custos", AlvoTipo: "config", AlvoNome: "custos", Motivo: motivo, Dados: map[string]any{"antes": antes, "depois": c}})
	})
	if err != nil {
		return CustosPlataforma{}, err
	}
	return s.custos(ctx)
}

// alertaPlanoPrejuizo guarda em Chave o título antigo: o alerta já enviado não vai de novo com o texto novo (ver Alerta.Chave).
func alertaPlanoPrejuizo(plano string) Alerta {
	nome := texto.Capitalizar(plano)
	return Alerta{Nivel: "atencao", Area: "empresas", Titulo: "O plano " + nome + " gera prejuízo neste mês", Chave: "O plano " + nome + " dá prejuízo neste mês", Detalhe: "O custo estimado das empresas pagantes excede a mensalidade."}
}

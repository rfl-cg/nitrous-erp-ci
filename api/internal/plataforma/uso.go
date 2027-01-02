package plataforma

import (
	"context"
	"nitrous/api/internal/platform/br"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

// ---------- Uso do produto (CD-09) ----------

// modulosDeEntidade liga cada entidade do histórico de alterações (audit_log) ao módulo que o dono reconhece. A ordem importa: vale o primeiro prefixo.
var modulosDeEntidade = []struct{ Modulo, Prefixo string }{
	{"Vendas", "pedido"}, {"Vendas", "situacao_pedido"}, {"Vendas", "vale_compra"}, {"Vendas", "mcp_pedido"}, {"Vendas", "meta_venda"}, {"Entregas", "entrega"},
	{"Compras", "compra"}, {"Compras", "cotacao"}, {"Compras", "recebimento_compra"}, {"Compras", "nota_compra"}, {"Compras", "situacao_compra"},
	{"Fiscal", "nota_fiscal"}, {"Fiscal", "nota_servico"}, {"Fiscal", "nota_lote"}, {"Fiscal", "fiscal_"}, {"Fiscal", "nfse_"}, {"Fiscal", "numeracao"},
	{"Contabilidade", "contab_"}, {"Contabilidade", "pacote_contador"},
	{"Financeiro", "lancamento"}, {"Financeiro", "boleto"}, {"Financeiro", "extrato"}, {"Financeiro", "conta_bancaria"}, {"Financeiro", "conta_fixa"},
	{"Financeiro", "conciliacao"}, {"Financeiro", "forma_pagamento"}, {"Financeiro", "plano_conta"}, {"Financeiro", "categoria_dre"},
	{"Financeiro", "condicao_pagamento"}, {"Financeiro", "situacao_financeiro"}, {"Financeiro", "fechamento"}, {"Financeiro", "tabela_rateio"},
	{"Estoque", "contagem_estoque"}, {"Estoque", "ajuste_estoque"}, {"Estoque", "transferencia"},
	{"Cadastros", "cliente"}, {"Cadastros", "fornecedor"}, {"Cadastros", "transportadora"}, {"Cadastros", "produto"}, {"Cadastros", "servico"},
	{"Cadastros", "grupo_produto"}, {"Cadastros", "funcionario"}, {"Cadastros", "loja"}, {"Cadastros", "usuario"}, {"Cadastros", "empresa"},
	// o canal de venda do cadastro é de Vendas, não dos Canais de venda (integração); a ordem vale: o primeiro prefixo
	{"Vendas", "canal_venda"}, {"Estoque", "motivo_perda_estoque"}, {"Vendas", "motivo_perda"}, {"Mensagens e marketing", "modelo_mensagem"},
	{"Canais de venda", "canal_"}, {"Mensagens e marketing", "mensagem"}, {"Mensagens e marketing", "monitor_"}, {"Mensagens e marketing", "mk_"},
	{"Assistente de IA", "ia"}, {"Rotas e agenda", "rota"}, {"Rotas e agenda", "visita"}, {"Rotas e agenda", "agenda_"}, {"Rotas e agenda", "prospeccao"},
	{"Integrações", "webhook"}, {"Integrações", "oauth_"}, {"Integrações", "migracao_"}, {"Integrações", "email_config"},
	{"Segurança", "seguranca_"}, {"Segurança", "aprovacao"}, {"Segurança", "alcada"},
}

func moduloDe(entidade string) string {
	for _, m := range modulosDeEntidade {
		if strings.HasPrefix(entidade, m.Prefixo) {
			return m.Modulo
		}
	}
	return "Outros"
}

type UsoModulo struct {
	Modulo      string  `json:"modulo"`
	Eventos     int64   `json:"eventos"`
	Empresas    int     `json:"empresas"`
	Usuarios    int     `json:"usuarios"`
	PctEmpresas float64 `json:"pct_empresas" doc:"Das empresas ativas e em teste"`
}

type UsoDia struct {
	Dia      string `json:"dia"`
	Usuarios int    `json:"usuarios"`
	Empresas int    `json:"empresas"`
}

type EmpresaEmRisco struct {
	EmpresaID       uuid.UUID  `json:"empresa_id"`
	Empresa         string     `json:"empresa"`
	Plano           string     `json:"plano"`
	Situacao        string     `json:"situacao"`
	Atual           int64      `json:"atividade_atual"`
	Anterior        int64      `json:"atividade_anterior"`
	QuedaPct        int        `json:"queda_pct"`
	UltimaAtividade *time.Time `json:"ultima_atividade,omitempty"`
	Motivo          string     `json:"motivo"`
}

type UsoProduto struct {
	JanelaDias   int              `json:"janela_dias" doc:"Tamanho de cada janela da comparação de risco"`
	UsuariosHoje int              `json:"usuarios_hoje"`
	Usuarios7    int              `json:"usuarios_7_dias"`
	Usuarios30   int              `json:"usuarios_30_dias"`
	Empresas7    int              `json:"empresas_7_dias"`
	Empresas30   int              `json:"empresas_30_dias"`
	EmpresasBase int              `json:"empresas_ativas_ou_em_teste"`
	PorDia       []UsoDia         `json:"por_dia" doc:"30 dias"`
	Modulos      []UsoModulo      `json:"modulos" doc:"Últimos 30 dias, do mais usado ao menos usado"`
	SemUso       []string         `json:"sem_uso" doc:"Módulos que nenhuma empresa usou em 30 dias"`
	EmRisco      []EmpresaEmRisco `json:"em_risco"`
	Nota         string           `json:"nota"`
}

const (
	janelaRisco  = 14
	quedaDeRisco = 40
	baseMinima   = 20 // ações na janela anterior para a comparação valer
)

// temBaseDeUso diz se a empresa tem com o que comparar: já existia antes da janela anterior e registrou atividade suficiente nela.
func temBaseDeUso(e infoEmpresa, anterior int64, agora time.Time) bool {
	return !e.Criada.After(agora.AddDate(0, 0, -2*janelaRisco)) && anterior >= baseMinima
}

func (s *Service) Uso(ctx context.Context) (UsoProduto, error) {
	d, err := s.Dono(ctx)
	if err != nil {
		return UsoProduto{}, err
	}
	out := UsoProduto{JanelaDias: janelaRisco, PorDia: []UsoDia{}, Modulos: []UsoModulo{}, SemUso: []string{}, EmRisco: []EmpresaEmRisco{},
		Nota: "A atividade é o que o histórico de alterações de cada empresa registra (criar, editar, emitir, baixar). Mostra quantidade, nunca o conteúdo."}
	var info map[uuid.UUID]infoEmpresa
	mods := map[string]*UsoModulo{}
	err = s.db.SysTx(ctx, func(tx pgx.Tx) error {
		var err error
		if info, err = s.infoEmpresas(ctx, tx); err != nil {
			return err
		}
		if err := tx.QueryRow(ctx, `SELECT usuarios_hoje, usuarios_7, usuarios_30, empresas_7, empresas_30 FROM app_console_uso_resumo()`).
			Scan(&out.UsuariosHoje, &out.Usuarios7, &out.Usuarios30, &out.Empresas7, &out.Empresas30); err != nil {
			return err
		}
		rows, err := tx.Query(ctx, `SELECT to_char(dia, 'YYYY-MM-DD'), usuarios, empresas FROM app_console_uso_dias(30) ORDER BY 1`)
		if err != nil {
			return err
		}
		porDia := map[string]UsoDia{}
		for rows.Next() {
			var x UsoDia
			if err := rows.Scan(&x.Dia, &x.Usuarios, &x.Empresas); err != nil {
				rows.Close()
				return err
			}
			porDia[x.Dia] = x
		}
		rows.Close()
		if err := rows.Err(); err != nil {
			return err
		}
		ref := s.Now().In(br.Local())
		for i := 29; i >= 0; i-- {
			k := ref.AddDate(0, 0, -i).Format("2006-01-02")
			x, ok := porDia[k]
			if !ok {
				x = UsoDia{Dia: k}
			}
			out.PorDia = append(out.PorDia, x)
		}
		// por módulo: as entidades do mesmo módulo somam eventos; empresas e usuários são o maior valor de uma entidade do grupo (sem dupla contagem exata, é um piso)
		mr, err := tx.Query(ctx, `SELECT entidade, eventos, empresas, usuarios FROM app_console_uso_modulos(30)`)
		if err != nil {
			return err
		}
		defer mr.Close()
		for mr.Next() {
			var ent string
			var ev int64
			var emp, usu int
			if err := mr.Scan(&ent, &ev, &emp, &usu); err != nil {
				return err
			}
			m := mods[moduloDe(ent)]
			if m == nil {
				m = &UsoModulo{Modulo: moduloDe(ent)}
				mods[m.Modulo] = m
			}
			m.Eventos += ev
			m.Empresas = max(m.Empresas, emp)
			m.Usuarios = max(m.Usuarios, usu)
		}
		if err := mr.Err(); err != nil {
			return err
		}
		mr.Close()
		ur, err := tx.Query(ctx, `SELECT empresa_id, atual, anterior, usuarios_atual, ultima_em FROM app_console_uso_empresas($1)`, janelaRisco)
		if err != nil {
			return err
		}
		defer ur.Close()
		for ur.Next() {
			var id uuid.UUID
			var atual, ant int64
			var usu int
			var ultima *time.Time
			if err := ur.Scan(&id, &atual, &ant, &usu, &ultima); err != nil {
				return err
			}
			e, ok := info[id]
			// só quem já existia antes da janela anterior tem base de comparação, e só importa quem paga ou testa
			if !ok || !e.viva() || !temBaseDeUso(e, ant, s.Now()) {
				continue
			}
			queda := int((ant - atual) * 100 / ant)
			motivo := ""
			switch {
			case atual == 0:
				motivo = "parou de usar o sistema"
				queda = 100
			case queda >= quedaDeRisco:
				motivo = "uso caiu " + strconv.Itoa(queda) + "% em " + strconv.Itoa(janelaRisco) + " dias"
			default:
				continue
			}
			out.EmRisco = append(out.EmRisco, EmpresaEmRisco{EmpresaID: id, Empresa: e.Nome, Plano: e.Plano, Situacao: e.Situacao, Atual: atual, Anterior: ant, QuedaPct: queda, UltimaAtividade: ultima, Motivo: motivo})
		}
		return ur.Err()
	})
	if err != nil {
		return out, err
	}
	for _, e := range info {
		if e.viva() {
			out.EmpresasBase++
		}
	}
	vistos := map[string]bool{}
	for _, m := range mods {
		if out.EmpresasBase > 0 {
			m.PctEmpresas = arred1(float64(m.Empresas) * 100 / float64(out.EmpresasBase))
			if m.PctEmpresas > 100 {
				m.PctEmpresas = 100
			}
		}
		vistos[m.Modulo] = true
		out.Modulos = append(out.Modulos, *m)
	}
	sort.Slice(out.Modulos, func(i, j int) bool { return out.Modulos[i].Eventos > out.Modulos[j].Eventos })
	conhecidos := map[string]bool{}
	for _, m := range modulosDeEntidade {
		if !conhecidos[m.Modulo] {
			conhecidos[m.Modulo] = true
			if !vistos[m.Modulo] {
				out.SemUso = append(out.SemUso, m.Modulo)
			}
		}
	}
	sort.Strings(out.SemUso)
	sort.Slice(out.EmRisco, func(i, j int) bool {
		if out.EmRisco[i].QuedaPct != out.EmRisco[j].QuedaPct {
			return out.EmRisco[i].QuedaPct > out.EmRisco[j].QuedaPct
		}
		return out.EmRisco[i].Anterior > out.EmRisco[j].Anterior
	})
	if len(out.EmRisco) > 30 {
		//texto:ok fatia de EmpresaEmRisco (ROB-33b: não é texto)
		out.EmRisco = out.EmRisco[:30]
	}
	s.auditarLeitura(ctx, d, "uso")
	return out, nil
}

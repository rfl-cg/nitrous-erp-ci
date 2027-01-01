package iam

import (
	"context"
	"encoding/json"
	"sort"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"nitrous/api/internal/platform/acesso"
	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/audit"
	"nitrous/api/internal/platform/br"
	"nitrous/api/internal/platform/perms"
)

// Relatório do piloto de permissões (PERM-34, docs/modulos/permissoes-v2.md §25.4 e docs/PRODUCAO.md «Piloto de permissões»). Só lê o que o modo
// sombra já grava (acesso_divergencias) e o histórico da empresa; não liga, não desliga e não ativa nada. Ligar a sombra e ativar são decisões
// do Rafael, separadas, e a troca do modo continua fora do produto (operação), registrada pelo gatilho da migration 1760.

// ModulosPiloto são os módulos do piloto: vendas e clientes.
var ModulosPiloto = []string{"vendas", "clientes"}

const (
	acaoPilotoExplicada = "piloto_divergencia_explicada"
	acaoPilotoCorrecao  = "piloto_correcao_registrada"
	acaoModoAlterado    = "modo_alterado"
)

// PilotoContagem é uma linha do relatório: quantas divergências houve num módulo, ação e motivo.
type PilotoContagem struct {
	Modulo    string `json:"modulo" enum:"vendas,clientes"`
	Acao      string `json:"acao" doc:"Chave da ação do catálogo"`
	Motivo    string `json:"motivo" enum:"sombra.mais_restrita,sombra.mais_permissiva"`
	Total     int    `json:"total"`
	Explicada bool   `json:"explicada" doc:"Alguém registrou por que essa diferença é esperada"`
}

// PilotoDia é o total de um dia civil (America/Sao_Paulo).
type PilotoDia struct {
	Dia          string `json:"dia" doc:"AAAA-MM-DD"`
	Divergencias int    `json:"divergencias"`
	Inexplicadas int    `json:"inexplicadas"`
}

// PilotoMarco é uma explicação ou uma correção registrada.
type PilotoMarco struct {
	Tipo         string    `json:"tipo" enum:"explicacao,correcao"`
	Modulo       string    `json:"modulo,omitempty"`
	Acao         string    `json:"acao,omitempty"`
	Motivo       string    `json:"motivo,omitempty"`
	Texto        string    `json:"texto"`
	Autor        string    `json:"autor"`
	RegistradoEm time.Time `json:"registrado_em"`
}

// PilotoRelatorio é o relatório de divergências da sombra para a empresa piloto.
type PilotoRelatorio struct {
	Modos       map[string]string      `json:"modos" doc:"Modo de cada módulo do piloto na empresa (compat, sombra ou ativo)"`
	EmSombra    bool                   `json:"em_sombra" doc:"Todos os módulos do piloto estão em sombra agora"`
	SombraDesde *time.Time             `json:"sombra_desde,omitempty" doc:"Quando os módulos do piloto entraram em sombra, pelo histórico da empresa"`
	De          string                 `json:"de" doc:"Primeiro dia do período, AAAA-MM-DD"`
	Ate         string                 `json:"ate" doc:"Último dia do período (hoje), AAAA-MM-DD"`
	Contagens   []PilotoContagem       `json:"contagens"`
	PorDia      []PilotoDia            `json:"por_dia"`
	Janela      acesso.ResultadoJanela `json:"janela"`
	Marcos      []PilotoMarco          `json:"marcos"`
	Aviso       string                 `json:"aviso" doc:"A sombra apenas registra: nada muda para os usuários, e a ativação depende de aprovação"`
}

// PilotoRelatorioEntrada escolhe o período.
type PilotoRelatorioEntrada struct {
	Dias int `json:"dias,omitempty" minimum:"1" maximum:"30" doc:"Quantidade de dias analisados, incluindo hoje (padrão 14; a retenção das divergências é de 30)"`
}

// PilotoMarcoEntrada registra uma explicação (diferença esperada) ou uma correção relevante (reinicia a contagem dos sete dias).
type PilotoMarcoEntrada struct {
	Tipo   string `json:"tipo" enum:"explicacao,correcao"`
	Modulo string `json:"modulo,omitempty" required:"false" enum:"vendas,clientes" doc:"Apenas na explicação"`
	Acao   string `json:"acao,omitempty" required:"false" maxLength:"120" doc:"Apenas na explicação: chave da ação"`
	Motivo string `json:"motivo,omitempty" required:"false" enum:"sombra.mais_restrita,sombra.mais_permissiva" doc:"Apenas na explicação"`
	Texto  string `json:"texto" minLength:"10" maxLength:"500" doc:"Por que a diferença é esperada, ou o que foi corrigido"`
}

func moduloPilotoEmSombra(modos map[string]string, modulo string) string {
	if m, ok := modos[modulo]; ok {
		return m
	}
	if m, ok := modos["*"]; ok {
		return m
	}
	return string(acesso.ModoCompat)
}

// RelatorioPiloto devolve as divergências da sombra por módulo, ação e motivo, por dia, e a conta dos sete dias seguidos.
func (s *Service) RelatorioPiloto(ctx context.Context, in PilotoRelatorioEntrada) (PilotoRelatorio, error) {
	if err := perms.Require(ctx, "config.grupos"); err != nil {
		return PilotoRelatorio{}, err
	}
	dias := in.Dias
	if dias <= 0 {
		dias = 14
	}
	if dias > 30 {
		dias = 30
	}
	hoje := br.HojeData()
	de := hoje.AddDate(0, 0, -(dias - 1))
	out := PilotoRelatorio{Modos: map[string]string{}, De: de.Format("2006-01-02"), Ate: hoje.Format("2006-01-02"),
		Contagens: []PilotoContagem{}, PorDia: []PilotoDia{}, Marcos: []PilotoMarco{},
		Aviso: "A sombra só registra o que mudaria: ninguém perde nem ganha acesso. Ativar a sombra e o bloqueio depende do OK do Rafael, cada um por vez."}
	var sombraDesde *time.Time
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		var bruto []byte
		if err := tx.QueryRow(ctx, `SELECT coalesce((SELECT modo FROM acesso_config), '{}'::jsonb)`).Scan(&bruto); err != nil {
			return err
		}
		modos := acesso.LerModos(bruto)
		out.EmSombra = true
		for _, m := range ModulosPiloto {
			md := moduloPilotoEmSombra(modos, m)
			out.Modos[m] = md
			out.EmSombra = out.EmSombra && md == string(acesso.ModoSombra)
		}
		var err error
		if sombraDesde, err = sombraDesdeDe(ctx, tx); err != nil {
			return err
		}
		if !out.EmSombra {
			sombraDesde = nil
		}
		out.SombraDesde = sombraDesde
		return s.lerPiloto(ctx, tx, de, &out)
	})
	if err != nil {
		return PilotoRelatorio{}, err
	}
	// a janela olha até 7 dias, mesmo que o período pedido seja menor
	return out, nil
}

// sombraDesdeDe percorre as trocas de modo (gatilho 1760) e devolve o instante em que todos os módulos do piloto passaram a sombra e ficaram.
func sombraDesdeDe(ctx context.Context, tx pgx.Tx) (*time.Time, error) {
	rows, err := tx.Query(ctx, `SELECT created_at, dados FROM audit_log WHERE entidade = 'politica' AND acao = $1 ORDER BY created_at, id`, acaoModoAlterado)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var desde *time.Time
	for rows.Next() {
		var em time.Time
		var dados struct {
			Depois map[string]string `json:"depois"`
		}
		var raw []byte
		if err := rows.Scan(&em, &raw); err != nil {
			return nil, err
		}
		if json.Unmarshal(raw, &dados) != nil {
			continue
		}
		todos := true
		for _, m := range ModulosPiloto {
			todos = todos && moduloPilotoEmSombra(dados.Depois, m) == string(acesso.ModoSombra)
		}
		switch {
		case todos && desde == nil:
			e := em
			desde = &e
		case !todos:
			desde = nil
		}
	}
	return desde, rows.Err()
}

func (s *Service) lerPiloto(ctx context.Context, tx pgx.Tx, de time.Time, out *PilotoRelatorio) error {
	// marcos (explicações e correções) de todo o histórico: uma correção antiga ainda pode estar dentro da janela
	rows, err := tx.Query(ctx, `SELECT acao, coalesce(dados->>'modulo',''), coalesce(dados->>'acao',''), coalesce(dados->>'motivo',''), coalesce(dados->>'texto',''), coalesce(ator_nome,''), created_at
		FROM audit_log WHERE entidade = 'politica' AND acao IN ($1, $2) ORDER BY created_at, id`, acaoPilotoExplicada, acaoPilotoCorrecao)
	if err != nil {
		return err
	}
	explicadas := map[string]bool{}
	var correcoes []time.Time
	for rows.Next() {
		var a string
		var m PilotoMarco
		if err := rows.Scan(&a, &m.Modulo, &m.Acao, &m.Motivo, &m.Texto, &m.Autor, &m.RegistradoEm); err != nil {
			rows.Close()
			return err
		}
		if a == acaoPilotoExplicada {
			m.Tipo = "explicacao"
			explicadas[m.Modulo+"|"+m.Acao+"|"+m.Motivo] = true
		} else {
			m.Tipo = "correcao"
			m.Modulo, m.Acao, m.Motivo = "", "", ""
			correcoes = append(correcoes, m.RegistradoEm)
		}
		out.Marcos = append(out.Marcos, m)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return err
	}
	// a janela precisa dos últimos 7 dias, e o período pedido pode ser menor: lê o que for maior
	inicio := de
	if min := br.HojeData().AddDate(0, 0, -acesso.JanelaPilotoDias); min.Before(inicio) {
		inicio = min
	}
	rows, err = tx.Query(ctx, `SELECT (criado_em AT TIME ZONE 'America/Sao_Paulo')::date, modulo, acao, motivo, count(*)::int
		FROM acesso_divergencias WHERE modulo = ANY($1) AND criado_em >= $2 GROUP BY 1, 2, 3, 4 ORDER BY 1, 2, 3, 4`, ModulosPiloto, inicio)
	if err != nil {
		return err
	}
	defer rows.Close()
	porDia := map[time.Time]*acesso.DiaPiloto{}
	totais := map[string]*PilotoContagem{}
	for rows.Next() {
		var dia time.Time
		var c PilotoContagem
		if err := rows.Scan(&dia, &c.Modulo, &c.Acao, &c.Motivo, &c.Total); err != nil {
			return err
		}
		c.Explicada = explicadas[c.Modulo+"|"+c.Acao+"|"+c.Motivo]
		d := br.DiaCivil(dia)
		pd := porDia[d]
		if pd == nil {
			pd = &acesso.DiaPiloto{Dia: d}
			porDia[d] = pd
		}
		pd.Divergencias += c.Total
		if !c.Explicada {
			pd.Inexplicadas += c.Total
		}
		if !d.Before(de) {
			k := c.Modulo + "|" + c.Acao + "|" + c.Motivo
			if t := totais[k]; t != nil {
				t.Total += c.Total
			} else {
				cc := c
				totais[k] = &cc
			}
		}
	}
	if err := rows.Err(); err != nil {
		return err
	}
	for _, t := range totais {
		out.Contagens = append(out.Contagens, *t)
	}
	sort.Slice(out.Contagens, func(i, j int) bool {
		a, b := out.Contagens[i], out.Contagens[j]
		if a.Total != b.Total {
			return a.Total > b.Total
		}
		return a.Modulo+a.Acao+a.Motivo < b.Modulo+b.Acao+b.Motivo
	})
	lista := make([]acesso.DiaPiloto, 0, len(porDia))
	for d := br.DiaCivil(de); !d.After(br.HojeData()); d = d.AddDate(0, 0, 1) {
		if pd := porDia[d]; pd != nil {
			lista = append(lista, *pd)
			if !d.Before(de) {
				out.PorDia = append(out.PorDia, PilotoDia{Dia: d.Format("2006-01-02"), Divergencias: pd.Divergencias, Inexplicadas: pd.Inexplicadas})
			}
		} else if !d.Before(de) {
			out.PorDia = append(out.PorDia, PilotoDia{Dia: d.Format("2006-01-02")})
		}
	}
	out.Janela = acesso.CalcularJanela(lista, correcoes, out.SombraDesde, time.Now())
	return nil
}

// RegistrarMarcoPiloto grava uma explicação («esta diferença é esperada») ou uma correção relevante (reinicia a contagem dos sete dias). Só
// anota no histórico: não muda o modo nem a política de ninguém.
func (s *Service) RegistrarMarcoPiloto(ctx context.Context, in PilotoMarcoEntrada) (PilotoRelatorio, error) {
	if err := perms.Require(ctx, "config.grupos"); err != nil {
		return PilotoRelatorio{}, err
	}
	campos := apperr.Fields{}
	texto := strings.TrimSpace(in.Texto)
	if n := utf8.RuneCountInString(texto); n < 10 || n > 500 {
		campos["texto"] = "Explique em 10 a 500 caracteres."
	}
	acao := acaoPilotoCorrecao
	dados := map[string]any{"texto": texto}
	switch in.Tipo {
	case "correcao":
	case "explicacao":
		acao = acaoPilotoExplicada
		if in.Modulo != "vendas" && in.Modulo != "clientes" {
			campos["modulo"] = "Escolha vendas ou clientes."
		}
		if in.Motivo != acesso.MotivoSombraMaisRestrita && in.Motivo != acesso.MotivoSombraMaisPermissiva {
			campos["motivo"] = "Escolha mais restrita ou mais permissiva."
		}
		if k := strings.TrimSpace(in.Acao); k == "" || len(k) > 120 || acesso.ModuloDe(acesso.Acao(k)) != in.Modulo {
			campos["acao"] = "Informe uma ação do módulo escolhido."
		}
		dados["modulo"], dados["acao"], dados["motivo"] = in.Modulo, strings.TrimSpace(in.Acao), in.Motivo
	default:
		campos["tipo"] = "Escolha explicação ou correção."
	}
	if len(campos) > 0 {
		return PilotoRelatorio{}, apperr.Invalid(campos)
	}
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		return audit.Log(ctx, tx, "politica", uuid.Must(uuid.NewV7()), acao, dados)
	})
	if err != nil {
		return PilotoRelatorio{}, err
	}
	return s.RelatorioPiloto(ctx, PilotoRelatorioEntrada{})
}

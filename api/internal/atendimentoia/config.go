package atendimentoia

import (
	"context"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/audit"
	"nitrous/api/internal/platform/authctx"
	"nitrous/api/internal/platform/br"
	"nitrous/api/internal/platform/perms"
	"nitrous/api/internal/platform/texto"
)

// Permissao é a que protege a configuração (a mesma dos canais de mensagem, onde a tela fica).
const Permissao = "config.canais"

// ConfigAtendimento é a regra das respostas automáticas da empresa. Desligada por padrão.
type ConfigAtendimento struct {
	Ligado          bool       `json:"ligado" doc:"As respostas automáticas só funcionam com isto ligado (padrão: desligado)"`
	HorarioInicio   string     `json:"horario_inicio" pattern:"^([01][0-9]|2[0-3]):[0-5][0-9]$|^$" doc:"HH:MM (Brasília). Vazio nos dois = o dia todo. Pode atravessar a meia-noite"`
	HorarioFim      string     `json:"horario_fim" pattern:"^([01][0-9]|2[0-3]):[0-5][0-9]$|^$" doc:"HH:MM"`
	DiasSemana      []int      `json:"dias_semana" maxItems:"500" doc:"1 = segunda … 7 = domingo"`
	Tom             string     `json:"tom" enum:"amigavel,formal,objetivo"`
	MaxRespostasDia int        `json:"max_respostas_dia" minimum:"1" maximum:"50" doc:"Respostas automáticas por conversa e por dia; passou, a conversa vai para uma pessoa"`
	TetoDiarioUSD   float64    `json:"teto_diario_usd" minimum:"0" maximum:"100" doc:"Gasto máximo por dia só com respostas automáticas (dentro do teto de IA da empresa). 0 desliga"`
	LojaID          *uuid.UUID `json:"loja_id" nullable:"true" doc:"Loja cujo preço, estoque e endereço a IA informa; vazio = a primeira loja ativa"`
	HorarioLoja     string     `json:"horario_loja" maxLength:"300" doc:"Horário de funcionamento da loja, em texto livre, que a IA repete ao cliente"`
}

// ConfigAtendimentoResposta é a configuração mais o que a tela mostra ao lado.
type ConfigAtendimentoResposta struct {
	ConfigAtendimento
	AtualizadoEm     *time.Time `json:"atualizado_em"`
	AtualizadoPor    string     `json:"atualizado_por"`
	IADisponivel     bool       `json:"ia_disponivel" doc:"Há um provedor de IA configurado no servidor"`
	IAEmpresaLiga    bool       `json:"ia_empresa_ligada" doc:"A IA da empresa está ligada (Configurações › IA); desligada, nada responde"`
	CanalPronto      bool       `json:"canal_pronto" doc:"O canal de WhatsApp está ligado"`
	GastoHojeUSD     float64    `json:"gasto_hoje_usd" doc:"Gasto de hoje só com respostas automáticas"`
	RespostasHoje    int        `json:"respostas_hoje"`
	EncaminhadasHoje int        `json:"encaminhadas_hoje"`
}

const (
	tetoPadraoMicro    = 500_000
	maxRespostasPadrao = 8
)

var hhmm = regexp.MustCompile(`^([01][0-9]|2[0-3]):[0-5][0-9]$`)

func configPadrao() ConfigAtendimento {
	return ConfigAtendimento{DiasSemana: []int{1, 2, 3, 4, 5, 6, 7}, Tom: "amigavel", MaxRespostasDia: maxRespostasPadrao, TetoDiarioUSD: float64(tetoPadraoMicro) / 1e6}
}

func lerConfig(ctx context.Context, tx pgx.Tx) (ConfigAtendimento, error) {
	c, _, _, err := lerConfigCompleta(ctx, tx)
	return c, err
}

func lerConfigCompleta(ctx context.Context, tx pgx.Tx) (ConfigAtendimento, *time.Time, string, error) {
	c := configPadrao()
	var atualizadoEm *time.Time
	var atualizadoPor string
	var dias []int16
	var micro int64
	err := tx.QueryRow(ctx, `SELECT ligado, coalesce(to_char(horario_inicio, 'HH24:MI'), ''), coalesce(to_char(horario_fim, 'HH24:MI'), ''), dias_semana, tom, max_respostas_dia,
		teto_diario_microusd, loja_id, horario_loja, atualizado_em, atualizado_por FROM ia_atendimento_config`).
		Scan(&c.Ligado, &c.HorarioInicio, &c.HorarioFim, &dias, &c.Tom, &c.MaxRespostasDia, &micro, &c.LojaID, &c.HorarioLoja, &atualizadoEm, &atualizadoPor)
	if err == pgx.ErrNoRows {
		return c, nil, "", nil
	}
	if err != nil {
		return c, nil, "", err
	}
	c.DiasSemana = c.DiasSemana[:0] //texto:ok fatia de inteiros
	for _, d := range dias {
		c.DiasSemana = append(c.DiasSemana, int(d))
	}
	c.TetoDiarioUSD = float64(micro) / 1e6
	return c, atualizadoEm, atualizadoPor, nil
}

func (c ConfigAtendimento) tetoMicro() int64 { return int64(c.TetoDiarioUSD*1e6 + 0.5) }

// DentroDoHorario diz se agora (em Brasília) cai no dia e na janela das respostas automáticas.
func (c ConfigAtendimento) DentroDoHorario(agora time.Time) bool {
	a := agora.In(br.Fuso)
	dia := int(a.Weekday())
	if dia == 0 {
		dia = 7
	}
	if c.HorarioInicio == "" || c.HorarioFim == "" {
		return slices.Contains(c.DiasSemana, dia)
	}
	min := a.Hour()*60 + a.Minute()
	ini, fim := minutos(c.HorarioInicio), minutos(c.HorarioFim)
	switch {
	case ini == fim: // janela vazia = o dia todo
		return slices.Contains(c.DiasSemana, dia)
	case ini < fim:
		return slices.Contains(c.DiasSemana, dia) && min >= ini && min < fim
	default: // atravessa a meia-noite: o trecho depois da meia-noite pertence ao dia em que a janela começou
		if min >= ini {
			return slices.Contains(c.DiasSemana, dia)
		}
		if min < fim {
			ontem := dia - 1
			if ontem == 0 {
				ontem = 7
			}
			return slices.Contains(c.DiasSemana, ontem)
		}
		return false
	}
}

func minutos(hm string) int {
	if len(hm) != 5 {
		return 0
	}
	return int(hm[0]-'0')*600 + int(hm[1]-'0')*60 + int(hm[3]-'0')*10 + int(hm[4]-'0')
}

// ConfigAtendimento devolve a configuração da empresa com o resumo do dia.
func (s *Service) ConfigAtendimento(ctx context.Context) (ConfigAtendimentoResposta, error) {
	if err := perms.Require(ctx, Permissao); err != nil {
		return ConfigAtendimentoResposta{}, err
	}
	var out ConfigAtendimentoResposta
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		c, em, por, err := lerConfigCompleta(ctx, tx)
		if err != nil {
			return err
		}
		out.ConfigAtendimento, out.AtualizadoEm, out.AtualizadoPor = c, em, por
		if err := tx.QueryRow(ctx, `SELECT coalesce((SELECT ia_ligada FROM ia_config), true)`).Scan(&out.IAEmpresaLiga); err != nil {
			return err
		}
		if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM msg_canais WHERE tipo = 'whatsapp' AND ativo)`).Scan(&out.CanalPronto); err != nil {
			return err
		}
		var gasto int64
		if err := tx.QueryRow(ctx, `SELECT coalesce(sum(custo_microusd), 0)::bigint FROM ia_gastos WHERE dia = `+sqlDia+` AND origem = 'atendimento'`).Scan(&gasto); err != nil {
			return err
		}
		out.GastoHojeUSD = float64(gasto) / 1e6
		return tx.QueryRow(ctx, `SELECT count(*) FILTER (WHERE decisao = 'respondeu'), count(*) FILTER (WHERE decisao = 'encaminhou') FROM msg_ia_decisoes
			WHERE (criado_em AT TIME ZONE 'America/Sao_Paulo')::date = `+sqlDia).Scan(&out.RespostasHoje, &out.EncaminhadasHoje)
	})
	out.IADisponivel = s.provedor(ctx, 0) != nil
	return out, err
}

const sqlDia = `(now() AT TIME ZONE 'America/Sao_Paulo')::date`

func (c *ConfigAtendimento) normalizar() error {
	c.HorarioInicio, c.HorarioFim = strings.TrimSpace(c.HorarioInicio), strings.TrimSpace(c.HorarioFim)
	if (c.HorarioInicio == "") != (c.HorarioFim == "") {
		return apperr.InvalidMsg("Informe o início e o fim do horário das respostas, ou deixe os dois vazios para valer o dia todo.")
	}
	for _, h := range []string{c.HorarioInicio, c.HorarioFim} {
		if h != "" && !hhmm.MatchString(h) {
			return apperr.InvalidMsg("Horário inválido: use HH:MM.")
		}
	}
	// SEG-37: o teto vale também no MCP, que não lê a tag maxItems
	f := apperr.Fields{}
	if !texto.CabeLista(f, "dias_semana", len(c.DiasSemana), texto.MaxOpcoes, "A lista de dias") {
		return f.Err()
	}
	if len(c.DiasSemana) == 0 {
		return apperr.InvalidMsg("Escolha ao menos um dia da semana.")
	}
	seen := map[int]bool{}
	dias := []int{}
	for _, d := range c.DiasSemana {
		if d < 1 || d > 7 {
			return apperr.InvalidMsg("Dia da semana inválido (1 = segunda … 7 = domingo).")
		}
		if !seen[d] {
			seen[d] = true
			dias = append(dias, d)
		}
	}
	slices.Sort(dias)
	c.DiasSemana = dias
	if c.Tom != "amigavel" && c.Tom != "formal" && c.Tom != "objetivo" {
		return apperr.InvalidMsg("Tom inválido.")
	}
	if c.MaxRespostasDia < 1 || c.MaxRespostasDia > 50 {
		return apperr.InvalidMsg("O máximo de respostas por conversa e por dia vai de 1 a 50.")
	}
	if c.TetoDiarioUSD < 0 || c.TetoDiarioUSD > 100 {
		return apperr.InvalidMsg("O gasto máximo por dia vai de 0 a 100 dólares.")
	}
	c.HorarioLoja = strings.TrimSpace(c.HorarioLoja)
	if len([]rune(c.HorarioLoja)) > 300 {
		return apperr.InvalidMsg("O horário da loja aceita até 300 caracteres.")
	}
	return nil
}

// SalvarConfig grava a configuração (config.canais). Ligar exige o canal de WhatsApp ligado.
func (s *Service) SalvarConfig(ctx context.Context, in ConfigAtendimento) (ConfigAtendimentoResposta, error) {
	if err := perms.Require(ctx, Permissao); err != nil {
		return ConfigAtendimentoResposta{}, err
	}
	if err := in.normalizar(); err != nil {
		return ConfigAtendimentoResposta{}, err
	}
	p := authctx.Atual(ctx)
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		if in.LojaID != nil {
			var ok bool
			if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM lojas WHERE id = $1 AND ativo)`, *in.LojaID).Scan(&ok); err != nil {
				return err
			}
			if !ok {
				return apperr.InvalidMsg("Loja não encontrada.")
			}
		}
		if in.Ligado {
			var canal bool
			if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM msg_canais WHERE tipo = 'whatsapp' AND ativo)`).Scan(&canal); err != nil {
				return err
			}
			if !canal {
				return apperr.Conflict("Ligue o canal de WhatsApp (Configurações › Canais de mensagem) antes de ligar as respostas automáticas.")
			}
		}
		dias := make([]int16, len(in.DiasSemana))
		for i, d := range in.DiasSemana {
			dias[i] = int16(d)
		}
		if _, err := tx.Exec(ctx, `INSERT INTO ia_atendimento_config (tenant_id, ligado, horario_inicio, horario_fim, dias_semana, tom, max_respostas_dia, teto_diario_microusd, loja_id, horario_loja, atualizado_por, atualizado_em)
			VALUES (app_tenant(), $1, nullif($2, '')::time, nullif($3, '')::time, $4, $5, $6, $7, $8, $9, $10, now())
			ON CONFLICT (tenant_id) DO UPDATE SET ligado = EXCLUDED.ligado, horario_inicio = EXCLUDED.horario_inicio, horario_fim = EXCLUDED.horario_fim, dias_semana = EXCLUDED.dias_semana,
				tom = EXCLUDED.tom, max_respostas_dia = EXCLUDED.max_respostas_dia, teto_diario_microusd = EXCLUDED.teto_diario_microusd, loja_id = EXCLUDED.loja_id,
				horario_loja = EXCLUDED.horario_loja, atualizado_por = EXCLUDED.atualizado_por, atualizado_em = now()`,
			in.Ligado, in.HorarioInicio, in.HorarioFim, dias, in.Tom, in.MaxRespostasDia, in.tetoMicro(), in.LojaID, in.HorarioLoja, p.Nome); err != nil {
			return err
		}
		return audit.Log(ctx, tx, "atendimento_ia", p.TenantID, "config", map[string]any{"ligado": in.Ligado, "tom": in.Tom, "max_respostas_dia": in.MaxRespostasDia})
	})
	if err != nil {
		return ConfigAtendimentoResposta{}, err
	}
	return s.ConfigAtendimento(ctx)
}

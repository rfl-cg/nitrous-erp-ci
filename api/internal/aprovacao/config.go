package aprovacao

import (
	"context"
	"encoding/json"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/shopspring/decimal"
	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/audit"
	"nitrous/api/internal/platform/authctx"
	"nitrous/api/internal/platform/num"
	"nitrous/api/internal/platform/perms"
)

// NivelFluxo é um nível de aprovação: quem aprova (permissão da alçada, uma pessoa, um grupo ou o supervisor da equipe de quem tem o limite),
// o valor máximo que o nível cobre e quantas pessoas diferentes precisam aprovar nele (N de M).
type NivelFluxo struct {
	Quem        string     `json:"quem" enum:"permissao,pessoa,grupo,supervisor" doc:"Quem aprova neste nível"`
	ID          *uuid.UUID `json:"id,omitempty" required:"false" doc:"Usuário (quem=pessoa) ou grupo de acesso (quem=grupo)"`
	Maximo      string     `json:"maximo,omitempty" required:"false" doc:"Valor máximo que este nível aprova; acima, só o próximo nível"`
	Necessarios int        `json:"necessarios,omitempty" required:"false" minimum:"1" maximum:"10" doc:"Aprovações de pessoas diferentes que o nível exige (padrão 1; 1 em quem=pessoa)"`
}

// FluxoConfig é a política das aprovações novas de uma regra de alçada. Vazio = o comportamento de hoje.
type FluxoConfig struct {
	Niveis           []NivelFluxo `json:"niveis" maxItems:"5"`
	ExpiraMin        *int         `json:"expira_min,omitempty" required:"false" minimum:"5" maximum:"10080" doc:"Prazo do pedido, em minutos (padrão 240 na venda e 1440 nos outros)"`
	ValidadeMin      *int         `json:"validade_min,omitempty" required:"false" minimum:"5" maximum:"10080" doc:"Quanto tempo a aprovada pode ser usada, em minutos (padrão 1440)"`
	EscalarAposMin   *int         `json:"escalar_apos_min,omitempty" required:"false" minimum:"5" maximum:"2880" doc:"Sem decisão neste prazo, o pedido vai ao grupo de escalada"`
	EscalarGrupo     *uuid.UUID   `json:"escalar_grupo,omitempty" required:"false" doc:"Grupo que recebe o pedido escalado (obrigatório com escalar_apos_min)"`
	Canal            string       `json:"canal,omitempty" required:"false" enum:"app,whatsapp,email,push," doc:"Como avisar quem aprova. Os links só são enviados com a opção da empresa ativada"`
	ExigeStepupAcima string       `json:"exige_stepup_acima,omitempty" required:"false" doc:"Acima deste valor a decisão pede o código do aplicativo autenticador"`
}

// armazenado devolve o JSON que as consultas (votar, atualizar, iniciar) leem.
func (f FluxoConfig) armazenado() ([]byte, error) {
	m := map[string]any{}
	niveis := make([]map[string]any, 0, len(f.Niveis))
	for _, n := range f.Niveis {
		x := map[string]any{}
		switch n.Quem {
		case "permissao", "supervisor":
			x[n.Quem] = true
		default:
			x[n.Quem] = n.ID.String()
		}
		if n.Maximo != "" {
			x["maximo"] = n.Maximo
		}
		if n.Necessarios > 1 {
			x["necessarios"] = n.Necessarios
		}
		niveis = append(niveis, x)
	}
	m["niveis"] = niveis
	for k, v := range map[string]*int{"expira_min": f.ExpiraMin, "validade_min": f.ValidadeMin, "escalar_apos_min": f.EscalarAposMin} {
		if v != nil {
			m[k] = *v
		}
	}
	if f.EscalarGrupo != nil {
		m["escalar_grupo"] = f.EscalarGrupo.String()
	}
	if f.Canal != "" && f.Canal != "app" {
		m["canal"] = f.Canal
	}
	if f.ExigeStepupAcima != "" {
		m["exige_stepup_acima"] = f.ExigeStepupAcima
	}
	return json.Marshal(m)
}

// lerFluxo é o inverso de armazenado; devolve nulo para o JSON vazio (regra sem fluxo).
func lerFluxo(raw []byte) *FluxoConfig {
	if len(raw) == 0 {
		return nil
	}
	var m struct {
		Niveis []map[string]any `json:"niveis"`
		Expira *int             `json:"expira_min"`
		Valid  *int             `json:"validade_min"`
		EscMin *int             `json:"escalar_apos_min"`
		EscGr  *uuid.UUID       `json:"escalar_grupo"`
		Canal  string           `json:"canal"`
		Stepup any              `json:"exige_stepup_acima"`
	}
	if json.Unmarshal(raw, &m) != nil {
		return nil
	}
	f := &FluxoConfig{Niveis: []NivelFluxo{}, ExpiraMin: m.Expira, ValidadeMin: m.Valid, EscalarAposMin: m.EscMin, EscalarGrupo: m.EscGr, Canal: m.Canal}
	if m.Stepup != nil {
		f.ExigeStepupAcima = anyStr(m.Stepup)
	}
	for _, x := range m.Niveis {
		n := NivelFluxo{Necessarios: 1}
		switch {
		case x["permissao"] == true:
			n.Quem = "permissao"
		case x["supervisor"] == true:
			n.Quem = "supervisor"
		case x["pessoa"] != nil:
			n.Quem = "pessoa"
			if id, err := uuid.Parse(anyStr(x["pessoa"])); err == nil {
				n.ID = &id
			}
		case x["grupo"] != nil:
			n.Quem = "grupo"
			if id, err := uuid.Parse(anyStr(x["grupo"])); err == nil {
				n.ID = &id
			}
		}
		if x["maximo"] != nil {
			n.Maximo = anyStr(x["maximo"])
		}
		if v, ok := x["necessarios"].(float64); ok && v > 1 {
			n.Necessarios = int(v)
		}
		f.Niveis = append(f.Niveis, n)
	}
	return f
}

func anyStr(v any) string {
	switch t := v.(type) {
	case string:
		return t
	case float64:
		return decimal.NewFromFloat(t).String()
	}
	return ""
}

// validarFluxo confere o fluxo recebido e devolve o JSON a gravar. Quem aprova precisa existir na empresa e o grupo de escalada também;
// a escalada exige prazo e grupo juntos (sem grupo o pedido ficaria sem quem decidir).
func validarFluxo(ctx context.Context, tx pgx.Tx, f *FluxoConfig) ([]byte, error) {
	if f == nil {
		return nil, nil
	}
	e := apperr.Fields{}
	if len(f.Niveis) == 0 {
		e.Add("fluxo", "Informe ao menos um nível de aprovação.")
	}
	for i, n := range f.Niveis {
		campo := "fluxo.niveis"
		switch n.Quem {
		case "permissao", "supervisor":
			if n.ID != nil {
				e.Add(campo, "Só «pessoa» e «grupo» levam um id.")
			}
		case "pessoa", "grupo":
			if n.ID == nil {
				e.Add(campo, "Escolha a pessoa ou o grupo do nível "+strconv.Itoa(i+1)+".")
				continue
			}
			var existe bool
			q := `SELECT EXISTS(SELECT 1 FROM users WHERE id=$1 AND ativo)`
			if n.Quem == "grupo" {
				q = `SELECT EXISTS(SELECT 1 FROM grupos_acesso WHERE id=$1)`
			}
			if err := tx.QueryRow(ctx, q, *n.ID).Scan(&existe); err != nil {
				return nil, err
			}
			if !existe {
				e.Add(campo, "A pessoa ou o grupo do nível "+strconv.Itoa(i+1)+" não existe ou está inativo.")
			}
			if n.Quem == "pessoa" && n.Necessarios > 1 {
				e.Add(campo, "Um nível de uma só pessoa não pode exigir mais de uma aprovação.")
			}
		default:
			e.Add(campo, "Escolha permissão, pessoa, grupo ou supervisor.")
		}
		if n.Maximo != "" {
			if v := num.Moeda(e, "fluxo.niveis", n.Maximo); !v.IsPositive() {
				e.Add("fluxo.niveis", "O valor máximo do nível precisa ser maior que zero.")
			} else {
				f.Niveis[i].Maximo = v.StringFixed(2)
			}
		}
	}
	if (f.EscalarAposMin == nil) != (f.EscalarGrupo == nil) {
		e.Add("fluxo.escalar_grupo", "A escalada pede o prazo e o grupo juntos.")
	}
	if f.EscalarGrupo != nil {
		var ok bool
		if err := tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM grupos_acesso WHERE id=$1)`, *f.EscalarGrupo).Scan(&ok); err != nil {
			return nil, err
		}
		if !ok {
			e.Add("fluxo.escalar_grupo", "O grupo de escalada não existe.")
		}
	}
	if f.ExigeStepupAcima != "" {
		f.ExigeStepupAcima = num.MoedaPositiva(e, "fluxo.exige_stepup_acima", f.ExigeStepupAcima).StringFixed(2)
	}
	if err := e.Err(); err != nil {
		return nil, err
	}
	return f.armazenado()
}

// ---------- Substitutos ----------

// Substituto é quem aprova no lugar de um titular durante um período (férias). Não herda poder do titular sobre o que ele mesmo pediu.
type Substituto struct {
	ID             uuid.UUID `json:"id"`
	TitularID      uuid.UUID `json:"titular_id"`
	TitularNome    string    `json:"titular_nome"`
	SubstitutoID   uuid.UUID `json:"substituto_id"`
	SubstitutoNome string    `json:"substituto_nome"`
	Tipo           string    `json:"tipo" enum:"compra,pagamento,venda,exportacao"`
	Inicio         time.Time `json:"inicio"`
	Fim            time.Time `json:"fim"`
}

type SubstitutoInput struct {
	TitularID    uuid.UUID `json:"titular_id"`
	SubstitutoID uuid.UUID `json:"substituto_id"`
	Tipo         string    `json:"tipo" enum:"compra,pagamento,venda,exportacao"`
	Inicio       time.Time `json:"inicio"`
	Fim          time.Time `json:"fim"`
}

// podeGerirSubstitutos: quem configura a alçada, ou o próprio titular (que aprova) cadastrando quem o cobre.
func podeGerirSubstitutos(ctx context.Context, titular uuid.UUID) error {
	if perms.Has(ctx, PermConfig) {
		return perms.RequireHumano(ctx, PermConfig, "Somente um usuário conectado pode alterar substitutos.")
	}
	if err := perms.RequireHumano(ctx, PermAprovar, "Somente um usuário conectado pode alterar substitutos."); err != nil {
		return err
	}
	if titular != authctx.Atual(ctx).UserID {
		return apperr.Forbidden("Você só cadastra o seu próprio substituto.")
	}
	return nil
}

func (s *Service) Substitutos(ctx context.Context) ([]Substituto, error) {
	if err := perms.Require(ctx, PermConfig+"|"+PermAprovar+"|"+PermVer); err != nil {
		return nil, err
	}
	out := []Substituto{}
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		rows, err := tx.Query(ctx, `SELECT s.id,s.titular_id,t.nome,s.usuario_id,u.nome,s.tipo,s.inicio,s.fim FROM aprovacao_substitutos s
 JOIN users t ON t.id=s.titular_id JOIN users u ON u.id=s.usuario_id WHERE s.fim>now()-interval '30 days' AND NOT s.delegacao ORDER BY s.inicio DESC LIMIT 200`)
		if err != nil {
			return err
		}
		out, err = pgx.CollectRows(rows, pgx.RowToStructByPos[Substituto])
		return err
	})
	return out, err
}

func (s *Service) DefinirSubstituto(ctx context.Context, in SubstitutoInput) (Substituto, error) {
	if err := podeGerirSubstitutos(ctx, in.TitularID); err != nil {
		return Substituto{}, err
	}
	e := apperr.Fields{}
	if !Tipo(in.Tipo).valido() && Tipo(in.Tipo) != Exportacao {
		e.Add("tipo", "Escolha compra, pagamento, venda ou exportação.")
	}
	if in.TitularID == in.SubstitutoID {
		e.Add("substituto_id", "O substituto precisa ser outra pessoa.")
	}
	agora := time.Now()
	if !in.Fim.After(in.Inicio) || in.Fim.Sub(in.Inicio) > 90*24*time.Hour {
		e.Add("fim", "O período precisa ter fim depois do início e até 90 dias.")
	}
	if !in.Fim.After(agora) {
		e.Add("fim", "O período já terminou.")
	}
	if err := e.Err(); err != nil {
		return Substituto{}, err
	}
	var out Substituto
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		var n int
		if err := tx.QueryRow(ctx, `SELECT count(*) FROM users WHERE id IN ($1,$2) AND ativo`, in.TitularID, in.SubstitutoID).Scan(&n); err != nil {
			return err
		}
		if n != 2 {
			return apperr.Invalid(map[string]string{"substituto_id": "O titular e o substituto precisam ser pessoas ativas da empresa."})
		}
		id := uuid.Must(uuid.NewV7())
		if _, err := tx.Exec(ctx, `INSERT INTO aprovacao_substitutos(id,tenant_id,titular_id,usuario_id,tipo,inicio,fim,criado_por) VALUES($1,app_tenant(),$2,$3,$4,$5,$6,$7)
 ON CONFLICT DO NOTHING`, id, in.TitularID, in.SubstitutoID, in.Tipo, in.Inicio, in.Fim, authctx.Atual(ctx).UserID); err != nil {
			return err
		}
		rows, err := tx.Query(ctx, `SELECT s.id,s.titular_id,t.nome,s.usuario_id,u.nome,s.tipo,s.inicio,s.fim FROM aprovacao_substitutos s
 JOIN users t ON t.id=s.titular_id JOIN users u ON u.id=s.usuario_id WHERE s.titular_id=$1 AND s.usuario_id=$2 AND s.tipo=$3 AND s.inicio=$4`, in.TitularID, in.SubstitutoID, in.Tipo, in.Inicio)
		if err != nil {
			return err
		}
		out, err = pgx.CollectExactlyOneRow(rows, pgx.RowToStructByPos[Substituto])
		if err != nil {
			return err
		}
		return audit.Log(ctx, tx, "alcada", out.ID, "substituto_definido", map[string]any{"titular_id": in.TitularID, "substituto_id": in.SubstitutoID, "tipo": in.Tipo, "inicio": in.Inicio, "fim": in.Fim})
	})
	return out, err
}

func (s *Service) RemoverSubstituto(ctx context.Context, id uuid.UUID) error {
	return s.db.Tx(ctx, func(tx pgx.Tx) error {
		var titular uuid.UUID
		if err := tx.QueryRow(ctx, `SELECT titular_id FROM aprovacao_substitutos WHERE id=$1 AND NOT delegacao FOR UPDATE`, id).Scan(&titular); err != nil {
			if err == pgx.ErrNoRows {
				return apperr.NotFound("Substituto")
			}
			return err
		}
		if err := podeGerirSubstitutos(ctx, titular); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `DELETE FROM aprovacao_substitutos WHERE id=$1`, id); err != nil {
			return err
		}
		return audit.Log(ctx, tx, "alcada", id, "substituto_removido", map[string]any{"titular_id": titular})
	})
}

// ---------- Opções da empresa (links por mensagem e política de exportação) ----------

// OpcoesAprovacao são os interruptores da empresa; tudo nasce desligado e nada muda enquanto estiver assim.
type OpcoesAprovacao struct {
	LinksPorMensagem bool        `json:"links_por_mensagem" doc:"Envia um link de uso único por aprovador elegível, válido por 15 minutos e vinculado à conta. Desativado por padrão"`
	Pessoas          []OpcaoNome `json:"pessoas,omitempty" required:"false" readOnly:"true" maxItems:"500" doc:"Pessoas ativas da empresa, para escolher o aprovador e o substituto (só leitura)"`
	Grupos           []OpcaoNome `json:"grupos,omitempty" required:"false" readOnly:"true" maxItems:"200" doc:"Grupos de acesso, para o nível por grupo e a escalada (só leitura)"`
	Exportacao       ConfigSaida `json:"exportacao" doc:"Quando a exportação pede motivo, aprovação de outra pessoa e marca de origem. Vale só com o módulo em modo ativo"`
	LoteAbaixoDe     string      `json:"lote_abaixo_de,omitempty" required:"false" maxLength:"20" doc:"Aprovação em lote só de pedidos com valor por item abaixo deste. Vazio (o padrão) = sem lote"`
}

// OpcaoNome é um id com o nome para escolher na tela.
type OpcaoNome struct {
	ID   uuid.UUID `json:"id"`
	Nome string    `json:"nome" maxLength:"150"`
}

func (s *Service) Opcoes(ctx context.Context) (OpcoesAprovacao, error) {
	if err := perms.Require(ctx, PermConfig+"|"+PermAprovar+"|"+PermVer); err != nil {
		return OpcoesAprovacao{}, err
	}
	var o OpcoesAprovacao
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		var e error
		if o.Exportacao, e = LerConfigSaida(ctx, tx); e != nil {
			return e
		}
		if e = tx.QueryRow(ctx, `SELECT coalesce((SELECT aprovacao_links FROM acesso_config),false), coalesce((SELECT aprovar_lote_abaixo::text FROM acesso_config),'')`).Scan(&o.LinksPorMensagem, &o.LoteAbaixoDe); e != nil {
			return e
		}
		for _, q := range []struct {
			dest *[]OpcaoNome
			sql  string
		}{{&o.Pessoas, `SELECT id,nome FROM users WHERE ativo ORDER BY nome LIMIT 500`}, {&o.Grupos, `SELECT id,nome FROM grupos_acesso ORDER BY nome LIMIT 200`}} {
			rows, e := tx.Query(ctx, q.sql)
			if e != nil {
				return e
			}
			if *q.dest, e = pgx.CollectRows(rows, pgx.RowToStructByPos[OpcaoNome]); e != nil {
				return e
			}
		}
		return nil
	})
	return o, err
}

func (s *Service) DefinirOpcoes(ctx context.Context, in OpcoesAprovacao) (OpcoesAprovacao, error) {
	if err := perms.RequireHumano(ctx, PermConfig, "Somente um usuário conectado pode alterar a alçada."); err != nil {
		return OpcoesAprovacao{}, err
	}
	e := apperr.Fields{}
	m, a := in.Exportacao.MotivoAcima, in.Exportacao.AprovarAcima
	if m != nil && *m < 0 || a != nil && *a < 0 {
		e.Add("exportacao", "Informe um número de linhas maior ou igual a zero.")
	}
	if m != nil && a != nil && *m > *a {
		e.Add("exportacao.motivo_acima", "O motivo precisa ser pedido antes da aprovação: use um número igual ou menor que o da aprovação.")
	}
	var lote *string
	if v := strings.TrimSpace(in.LoteAbaixoDe); v != "" {
		x := num.S2(num.MoedaPositiva(e, "lote_abaixo_de", v))
		lote = &x
	}
	if err := e.Err(); err != nil {
		return OpcoesAprovacao{}, err
	}
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `INSERT INTO acesso_config(tenant_id,aprovacao_links,exportar_motivo_acima,exportar_aprovar_acima,exportar_marca,aprovar_lote_abaixo) VALUES(app_tenant(),$1,$2,$3,$4,$5::numeric)
 ON CONFLICT(tenant_id) DO UPDATE SET aprovacao_links=$1,exportar_motivo_acima=$2,exportar_aprovar_acima=$3,exportar_marca=$4,aprovar_lote_abaixo=$5::numeric`, in.LinksPorMensagem, m, a, in.Exportacao.Marca, lote); err != nil {
			return err
		}
		return audit.Log(ctx, tx, "alcada", uuid.Must(uuid.NewV7()), "opcoes_definidas", in)
	})
	if err != nil {
		return OpcoesAprovacao{}, err
	}
	return s.Opcoes(ctx)
}

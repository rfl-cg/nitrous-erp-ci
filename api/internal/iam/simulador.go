package iam

import (
	"context"
	"slices"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"nitrous/api/internal/platform/acesso"
	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/audit"
	"nitrous/api/internal/platform/authctx"
	"nitrous/api/internal/platform/db"
	"nitrous/api/internal/platform/texto"
)

// Simulador, «explicar» e capacidades (PERM-29, permissoes-v2.md §22). Tudo aqui usa o mesmo motor das camadas (acesso.CompilarCamadas,
// Efetivas.Decidir/EmVigor, acesso.Diferenciar) que a prévia da publicação (politica.go): «o simulador disse sim», «a prévia disse sim» e
// «a API deixou» não divergem (P8). Nenhuma função grava dado de negócio, cria aprovação, consome limite ou avisa alguém; a simulação
// registra só um evento «simulacao» na trilha, sem o conteúdo.

// SimuladorSujeito é quem (ou o quê) se avalia: uma pessoa como está; uma pessoa com outros grupos adicionais e/ou outros ajustes; um grupo
// de pessoa hipotética; ou a pessoa com o rascunho de política do autor da simulação.
type SimuladorSujeito struct {
	UsuarioID        *uuid.UUID     `json:"usuario_id,omitempty" required:"false" doc:"Pessoa avaliada; sem ela, vale uma pessoa hipotética com os grupos de «grupos»"`
	Grupos           []uuid.UUID    `json:"grupos,omitempty" required:"false" maxItems:"50" doc:"Altera os grupos adicionais (com pessoa) ou define os grupos (sem pessoa); lista vazia = nenhum"`
	Ajustes          []AcessoAjuste `json:"ajustes,omitempty" required:"false" maxItems:"200" doc:"Troca os ajustes individuais; lista vazia = nenhum"`
	RascunhoPolitica bool           `json:"rascunho_politica,omitempty" required:"false" doc:"Aplica o seu rascunho de política aos grupos"`
}

// SimuladorContexto é o momento e o lugar da requisição simulada.
type SimuladorContexto struct {
	Canal string `json:"canal,omitempty" required:"false" enum:"web,mcp"`
	App   string `json:"app,omitempty" required:"false" enum:"campo,web"`

	Agora *time.Time `json:"agora,omitempty" required:"false" doc:"Instante avaliado; vazio: agora"`
	IP    string     `json:"ip,omitempty" required:"false" maxLength:"64" doc:"Endereço de origem; vazio: IP atual"`
}

// SimuladorEntrada é o pedido de simulação.
type SimuladorEntrada struct {
	Sujeito  SimuladorSujeito  `json:"sujeito"`
	Acao     string            `json:"acao" minLength:"3" maxLength:"120" doc:"Chave do catálogo, ex.: vendas.vendas.excluir"`
	Contexto SimuladorContexto `json:"contexto"`
}

// SimuladorCondicao é uma condição de contexto da pessoa (horário, rede) e se ela é atendida.
type SimuladorCondicao struct {
	Regra   string `json:"regra" enum:"horario,ip,grupo"`
	Atende  bool   `json:"atende"`
	Detalhe string `json:"detalhe"`
}

// SimuladorResultado é a decisão simulada com os motivos.
type SimuladorResultado struct {
	Pessoa    string              `json:"pessoa,omitempty"`
	Acao      string              `json:"acao"`
	Permitido bool                `json:"permitido" doc:"O que valeria: a ação em vigor e todas as condições de contexto atendidas"`
	EmVigor   bool                `json:"em_vigor" doc:"A ação vale pelo modo do módulo (nova nos módulos ativos, a de hoje nos demais), sem o contexto"`
	Compat    bool                `json:"compat"`
	Novo      bool                `json:"novo"`
	Modo      string              `json:"modo"`
	Codigo    string              `json:"codigo"`
	Origem    acesso.OrigemRegra  `json:"origem"`
	Texto     string              `json:"texto"`
	Condicoes []SimuladorCondicao `json:"condicoes"`
}

// SimuladorComparacaoEntrada compara dois sujeitos.
type SimuladorComparacaoEntrada struct {
	A SimuladorSujeito `json:"a"`
	B SimuladorSujeito `json:"b"`
}

// SimuladorComparacao é o que B tem a mais (ganha) e a menos (perde) em relação a A.
type SimuladorComparacao struct {
	PessoaA string   `json:"pessoa_a,omitempty"`
	PessoaB string   `json:"pessoa_b,omitempty"`
	Ganha   []string `json:"ganha" doc:"Ações que B tem e A não"`
	Perde   []string `json:"perde" doc:"Ações que A tem e B não"`
	Iguais  bool     `json:"iguais"`
}

// SimuladorImpactoEntrada pede o impacto de um rascunho (vazio = o seu).
type SimuladorImpactoEntrada struct {
	RascunhoID *uuid.UUID `json:"rascunho_id,omitempty" required:"false" doc:"Rascunho de outra pessoa; vazio: o seu"`
}

// EuAcesso é «o que eu posso fazer»: as ações em vigor, de onde vêm, e os limites efetivos.
type EuAcesso struct {
	Pessoa  string                      `json:"pessoa"`
	Modos   map[string]string           `json:"modos"`
	Acoes   []acesso.AcessoLinhaEfetiva `json:"acoes" doc:"Apenas as ações atualmente válidas para o usuário conectado"`
	Limites AcessoLimitesEfetivos       `json:"limites"`
}

// EuExplicacao explica uma decisão de quem pergunta.
type EuExplicacao struct {
	SimuladorResultado
	Dica string `json:"dica,omitempty"`
}

// camadasDoSujeito monta as camadas do sujeito. Só lê.
func (s *Service) camadasDoSujeito(ctx context.Context, tx pgx.Tx, su SimuladorSujeito, agora time.Time) (acesso.Camadas, string, error) {
	var cam acesso.Camadas
	f := apperr.Fields{}
	if !texto.CabeLista(f, "grupos", len(su.Grupos), texto.MaxGruposSimulacao, "A lista de grupos") {
		return cam, "", f.Err()
	}
	nome := ""
	if su.UsuarioID != nil {
		n, achou, err := db.NomeDe(ctx, tx, "users", *su.UsuarioID)
		if err != nil {
			return cam, "", err
		}
		if !achou {
			return cam, "", apperr.NotFound("Pessoa")
		}
		nome = n
		if cam, _, err = acesso.LerCamadas(ctx, tx, *su.UsuarioID, agora); err != nil {
			return cam, "", err
		}
	} else if su.Grupos == nil && !su.RascunhoPolitica {
		return cam, "", apperr.Invalid(map[string]string{"sujeito": "Informe a pessoa ou os grupos a simular."})
	}
	if su.Grupos != nil {
		if err := db.ConferirIds(ctx, tx, f, "grupos", db.GruposAcesso, "Algum grupo escolhido não existe.", su.Grupos...); err != nil {
			return cam, "", err
		}
		if err := f.Err(); err != nil {
			return cam, "", err
		}
		dados, err := dadosGrupos(ctx, tx, su.Grupos)
		if err != nil {
			return cam, "", err
		}
		var mantidos []acesso.GrupoCamada
		for _, g := range cam.Grupos {
			if g.Principal {
				mantidos = append(mantidos, g)
			}
		}
		temPrincipal := len(mantidos) > 0
		for _, id := range su.Grupos {
			g, ok := dados[id]
			if !ok || (len(mantidos) > 0 && mantidos[0].ID == id) {
				continue
			}
			gc := acesso.GrupoCamada{Contexto: g.Contexto, ID: g.ID, Nome: g.Nome, Tipo: acesso.TipoGrupo(g.Tipo), Concede: g.Permissoes, Nega: g.Negadas}
			if !temPrincipal && gc.Tipo == acesso.TipoPapel {
				gc.Principal, temPrincipal = true, true
			}
			mantidos = append(mantidos, gc)
		}
		cam.Grupos = mantidos
	}
	if su.Ajustes != nil {
		cam.Ajustes = make([]acesso.AjusteCamada, 0, len(su.Ajustes))
		for _, a := range su.Ajustes {
			if _, ok := acesso.Info(acesso.Acao(a.Acao)); !ok {
				return cam, "", apperr.Invalid(map[string]string{"ajustes": "Há um ajuste com ação que não existe: " + a.Acao})
			}
			cam.Ajustes = append(cam.Ajustes, acesso.AjusteCamada{Acao: a.Acao, Efeito: a.Efeito, Motivo: a.Motivo})
		}
	}
	if su.RascunhoPolitica {
		r, err := lerRascunhoLinha(tx.QueryRow(ctx, sqlRascunho+` WHERE r.autor_id = $1`, authctx.Atual(ctx).DonoID()))
		if err == pgx.ErrNoRows {
			return cam, "", apperr.NotFound("Rascunho")
		}
		if err != nil {
			return cam, "", err
		}
		estados := make(map[uuid.UUID]acesso.EstadoGrupo, len(r.Grupos))
		for _, g := range r.Grupos {
			estados[g.ID] = acesso.EstadoGrupo{ID: g.ID, Nome: g.Nome, Tipo: acesso.TipoGrupo(g.Tipo), Permissoes: g.Permissoes, Negadas: g.Negadas}
		}
		cam = cam.ComEstados(estados)
	}
	return cam, nome, nil
}

// avaliar aplica o motor às camadas e junta o horário e a rede da pessoa (as mesmas regras do login: grade e IPs do funcionário).
func (s *Service) avaliar(ctx context.Context, tx pgx.Tx, cam acesso.Camadas, usuario *uuid.UUID, acao string, ctxSim SimuladorContexto, modos map[string]string) (SimuladorResultado, error) {
	if _, ok := acesso.Info(acesso.Acao(acao)); !ok {
		return SimuladorResultado{}, apperr.Invalid(map[string]string{"acao": "Essa ação não existe no catálogo de permissões."})
	}
	e := acesso.CompilarCamadas(cam)
	v := e.Decidir(acao)
	modo := acesso.ModoEm(modos, acesso.ModuloDe(acesso.Acao(acao)))
	var compat bool
	for _, l := range e.Visao(modos) {
		if l.Chave == acao {
			compat = l.Compat
			break
		}
	}
	r := SimuladorResultado{Acao: acao, Compat: compat, Novo: v.Permitido, Modo: string(modo), Codigo: v.Codigo, Origem: v.Origem, Condicoes: []SimuladorCondicao{}}
	r.EmVigor = e.EmVigor(acao, modos)
	r.Texto = acesso.TextoVeredito(acao, v)
	if modo != acesso.ModoAtivo {
		hoje := "negada"
		if compat {
			hoje = "permitida"
		}
		r.Texto = "O módulo está em modo «" + string(modo) + "»: atualmente vale o grupo principal e a ação é " + hoje + ". Com as camadas novas: " + r.Texto
	}
	r.Permitido = r.EmVigor
	agora := s.Now()
	if ctxSim.Agora != nil {
		agora = *ctxSim.Agora
	}
	req := acesso.Requisicao{Quando: agora.In(s.loc), IP: ctxSim.IP, Canal: ctxSim.Canal}
	if req.Canal == "" || req.Canal == "api" {
		req.Canal = acesso.CanalWeb
	}
	if req.IP == "" {
		req.IP = authctx.IP(ctx)
	}
	if usuario != nil {
		var grade *string
		var ips []string
		err := tx.QueryRow(ctx, `SELECT f.horario_grade, coalesce(f.ips, ARRAY[]::text[]) FROM funcionarios f WHERE f.user_id = $1 AND f.deleted_at IS NULL`, *usuario).Scan(&grade, &ips)
		if err != nil && err != pgx.ErrNoRows {
			return r, err
		}
		if err == nil {

			if grade != nil {
				req.GradePropria = *grade != GradeSempre
				ok := GradePermite(*grade, agora.In(s.loc))
				d := "O horário cai numa faixa permitida da grade da pessoa."
				if !ok {
					d = "O horário cai fora da grade de horários da pessoa."
				}
				r.Condicoes = append(r.Condicoes, SimuladorCondicao{Regra: "horario", Atende: ok, Detalhe: d})
				r.Permitido = r.Permitido && ok
			}
			if len(ips) > 0 {
				ok := IPPermitido(ips, req.IP)
				d := "O IP está na lista permitida da pessoa."
				if !ok {
					d = "O IP não está na lista permitida da pessoa."
				}
				r.Condicoes = append(r.Condicoes, SimuladorCondicao{Regra: "ip", Atende: ok, Detalhe: d})
				r.Permitido = r.Permitido && ok
			}
		}
	}
	if acesso.ModoSessoes(modos) == acesso.ModoAtivo {
		p := authctx.Atual(ctx)
		c, err := cam.Contexto(ctx, tx, p.TenantID)
		if err != nil {
			return r, err
		}
		d, negadas := c.Avaliar(req, p.LojaID)
		if d.Negado || slices.Contains(negadas, acao) || (c.Campo && (ctxSim.App != "campo" || !acesso.AcaoCampo(acao))) {
			detalhe := d.Texto
			if detalhe == "" {
				detalhe = "O grupo restringe esta ação neste horário, rede ou aplicativo."
			}
			r.Codigo = "contexto_negado"
			r.Permitido = false
			r.Condicoes = append(r.Condicoes, SimuladorCondicao{Regra: "grupo", Atende: false, Detalhe: detalhe})
		}
	}
	if req.Canal == acesso.CanalMCP && usuario != nil && acesso.ModoEm(modos, "ia") == acesso.ModoAtivo && r.Codigo != "contexto_negado" {
		p := authctx.Atual(ctx)
		f, err := acesso.LerPerfilIA(ctx, tx, p.TenantID, *usuario, p.LojaID, agora)
		if err != nil {
			return r, err
		}
		if d, err := acesso.ConferirCanalMCP(authctx.Principal{TenantID: p.TenantID, UserID: *usuario, Tipo: "usuario", AcessoModos: modos}, f, p.LojaID); err != nil {
			r.Codigo = "contexto_negado"
			r.Permitido = false
			r.Condicoes = append(r.Condicoes, SimuladorCondicao{Regra: "grupo", Atende: false, Detalhe: d.Texto})
		}
	}
	for _, c := range r.Condicoes {
		if !c.Atende {
			r.Texto += " Negado pelo contexto: " + c.Detalhe
		}
	}
	return r, nil
}

// Simular avalia uma ação para o sujeito, sem efeito. Exige config.grupos (revela a estrutura do acesso de outra pessoa, nunca os dados dela).
func (s *Service) Simular(ctx context.Context, in SimuladorEntrada) (SimuladorResultado, error) {
	p := authctx.Atual(ctx)
	if err := s.exigirAdministrarAcesso(ctx); err != nil && !(p.Canal == "mcp" && p.PodeSimularAcesso) {
		return SimuladorResultado{}, err
	}
	var out SimuladorResultado
	modos := authctx.Atual(ctx).AcessoModos
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		agora := s.Now()
		if in.Contexto.Agora != nil {
			agora = *in.Contexto.Agora
		}
		cam, nome, err := s.camadasDoSujeito(ctx, tx, in.Sujeito, agora)
		if err != nil {
			return err
		}
		if out, err = s.avaliar(ctx, tx, cam, in.Sujeito.UsuarioID, in.Acao, in.Contexto, modos); err != nil {
			return err
		}
		out.Pessoa = nome
		return audit.Log(ctx, tx, "politica", uuid.Must(uuid.NewV7()), "simulacao", map[string]any{"tipo": "simular"})
	})
	return out, err
}

// Comparar diz o que B tem a mais e a menos que A (pessoas, ou a mesma pessoa com e sem o rascunho).
func (s *Service) Comparar(ctx context.Context, in SimuladorComparacaoEntrada) (SimuladorComparacao, error) {
	if err := s.exigirAdministrarAcesso(ctx); err != nil {
		return SimuladorComparacao{}, err
	}
	out := SimuladorComparacao{Ganha: []string{}, Perde: []string{}}
	modos := authctx.Atual(ctx).AcessoModos
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		agora := s.Now()
		a, na, err := s.camadasDoSujeito(ctx, tx, in.A, agora)
		if err != nil {
			return err
		}
		b, nb, err := s.camadasDoSujeito(ctx, tx, in.B, agora)
		if err != nil {
			return err
		}
		d := acesso.Diferenciar(acesso.CompilarCamadas(a), acesso.CompilarCamadas(b), modos)
		out.PessoaA, out.PessoaB, out.Ganha, out.Perde, out.Iguais = na, nb, d.Ganha, d.Perde, d.Vazia()
		return audit.Log(ctx, tx, "politica", uuid.Must(uuid.NewV7()), "simulacao", map[string]any{"tipo": "comparar"})
	})
	return out, err
}

// Capacidades é a matriz completa de outra pessoa (a visão efetiva de EfetivoPessoa, a mesma conta).
func (s *Service) Capacidades(ctx context.Context, id uuid.UUID) (AcessoEfetivo, error) {
	return s.EfetivoPessoa(ctx, id)
}

// ImpactoSimulado é o impacto de um rascunho: a mesma conta da prévia da publicação.
func (s *Service) ImpactoSimulado(ctx context.Context, in SimuladorImpactoEntrada) (PoliticaImpacto, error) {
	id := uuid.Nil
	if in.RascunhoID != nil {
		id = *in.RascunhoID
	}
	return s.ImpactoRascunho(ctx, id)
}

// EuAcesso devolve o que quem pergunta pode fazer hoje (a pessoa logada, o dono da chave de API ou o usuário do OAuth), com os limites.
// Não exige permissão: é só o que vale para si.
func (s *Service) EuAcesso(ctx context.Context) (EuAcesso, error) {
	dono := authctx.Atual(ctx).DonoID()
	if dono == uuid.Nil {
		return EuAcesso{}, apperr.Forbidden("Este acesso não está vinculado a uma pessoa: não há acesso a exibir.")
	}
	out := EuAcesso{Modos: s.modosVisiveis(ctx), Acoes: []acesso.AcessoLinhaEfetiva{}}
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		nome, _, err := db.NomeDe(ctx, tx, "users", dono)
		if err != nil {
			return err
		}
		out.Pessoa = nome
		cam, _, err := acesso.LerCamadas(ctx, tx, dono, s.Now())
		if err != nil {
			return err
		}
		for _, l := range acesso.CompilarCamadas(cam).Visao(authctx.Atual(ctx).AcessoModos) {
			if l.EmVigor {
				out.Acoes = append(out.Acoes, l)
			}
		}
		return nil
	})
	if err != nil {
		return out, err
	}
	out.Limites, err = s.limitesEfetivos(ctx, dono, nil, true)
	return out, err
}

// naSegundaPessoa passa os textos do motor, escritos para quem administra («da pessoa»), para quem pergunta sobre si.
var naSegundaPessoa = strings.NewReplacer(
	"nenhum grupo da pessoa concede", "nenhum dos seus grupos concede",
	"em um ajuste individual da pessoa", "no seu ajuste individual",
	"da grade de horários da pessoa", "da sua grade de horários",
	"da grade da pessoa", "da sua grade",
	"na lista permitida da pessoa", "na sua lista permitida",
)

// EuExplicar explica por que quem pergunta pode ou não pode uma ação (o «por que fui barrado?»). Só a própria decisão.
func (s *Service) EuExplicar(ctx context.Context, acao string) (EuExplicacao, error) {
	p := authctx.Atual(ctx)
	dono := p.DonoID()
	if dono == uuid.Nil {
		return EuExplicacao{}, apperr.Forbidden("Este acesso não está vinculado a uma pessoa: não há acesso a explicar.")
	}
	var out EuExplicacao
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		cam, _, err := acesso.LerCamadas(ctx, tx, dono, s.Now())
		if err != nil {
			return err
		}
		r, err := s.avaliar(ctx, tx, cam, &dono, acao, SimuladorContexto{IP: authctx.IP(ctx), Canal: p.Canal, App: map[bool]string{true: "campo"}[p.SoCampo]}, p.AcessoModos)
		r.Texto = naSegundaPessoa.Replace(r.Texto)
		for i := range r.Condicoes {
			r.Condicoes[i].Detalhe = naSegundaPessoa.Replace(r.Condicoes[i].Detalhe)
		}
		out.SimuladorResultado = r
		return err
	})
	if err == nil && !out.Permitido {
		out.Dica = "Solicite a liberação a quem administra os grupos de acesso, ou use um aprovador quando a ação tiver limite."
	}
	return out, err
}

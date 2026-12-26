package equipes

import (
	"context"
	"sort"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"nitrous/api/internal/platform/acesso"
	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/audit"
	"nitrous/api/internal/platform/perms"
)

// Escopo de registro por grupo (PERM-06, docs/modulos/permissoes-v2.md §9): a coluna «Alcance» do editor de grupos (Meus · Equipe · Loja ·
// Todos). Mora aqui, ao lado das equipes, porque o nível «equipe» só existe por causa delas; a regra grava em escopos_registro
// (sujeito «grupo», papel «concede») e o motor acesso.Escopo é quem a aplica, só nos módulos que a empresa liga em «ativo».
const (
	permEscopos         = "config.grupos"
	entidadeGrupoAcesso = "grupo_acesso"
)

// EscopoOperacaoInfo é uma linha do editor para um domínio.
type EscopoOperacaoInfo struct {
	Operacao    string `json:"operacao" enum:"ver,editar" doc:"«ver» lista e lê; «editar» também edita, exclui e opera"`
	Rotulo      string `json:"rotulo"`
	Padrao      string `json:"padrao" doc:"Nível que vale sem regra para quem não tem a permissão ampla do domínio (a regra de hoje)"`
	PadraoAmplo string `json:"padrao_amplo" doc:"Nível que vale sem regra para quem tem a permissão ampla (rotas.ver, vendas.comissoes.todos...)"`
}

// EscopoDominioInfo descreve um domínio que aceita regra de escopo.
type EscopoDominioInfo struct {
	Dominio   string               `json:"dominio" doc:"Chave do domínio (§9.1): clientes, vendas, agenda, entregas..."`
	Rotulo    string               `json:"rotulo"`
	Area      string               `json:"area"`
	Niveis    []string             `json:"niveis" doc:"Níveis aceitos, do mais estreito ao mais amplo: proprio, equipe, loja, empresa"`
	Operacoes []EscopoOperacaoInfo `json:"operacoes"`
	Texto     string               `json:"texto" doc:"O que vale hoje, sem regra"`
}

// EscopoRegra é a regra de um grupo para um domínio e operação.
type EscopoRegra struct {
	Dominio  string `json:"dominio"`
	Operacao string `json:"operacao" enum:"ver,editar"`
	Nivel    string `json:"nivel" enum:"proprio,equipe,loja,empresa,nada"`
}

// EscoposGrupo são as regras de escopo de um grupo; sem linha para o domínio, vale o padrão compatível.
type EscoposGrupo struct {
	GrupoID uuid.UUID     `json:"grupo_id"`
	Regras  []EscopoRegra `json:"regras"`
}

// EscoposGrupoInput substitui todas as regras do grupo (o que não vier volta ao padrão compatível).
type EscoposGrupoInput struct {
	Regras []EscopoRegra `json:"regras" maxItems:"60"`
}

func nomesDosNiveis(ns []acesso.Nivel) []string {
	out := make([]string, 0, len(ns))
	for _, n := range ns {
		out = append(out, n.String())
	}
	return out
}

// EscoposCatalogo lista os domínios que aceitam regra, com os níveis e o padrão de hoje de cada um (a tela e o MCP leem a mesma lista).
func (s *Service) EscoposCatalogo(ctx context.Context) ([]EscopoDominioInfo, error) {
	if err := perms.Require(ctx, permEscopos); err != nil {
		return nil, err
	}
	out := []EscopoDominioInfo{}
	for _, i := range acesso.CatalogoDeEscopos() {
		d := EscopoDominioInfo{Dominio: string(i.Dominio), Rotulo: i.Rotulo, Area: i.Area, Niveis: nomesDosNiveis(i.Niveis), Texto: i.Texto, Operacoes: []EscopoOperacaoInfo{}}
		for _, o := range i.Operacoes {
			d.Operacoes = append(d.Operacoes, EscopoOperacaoInfo{Operacao: string(o.Operacao), Rotulo: o.Rotulo, Padrao: o.Padrao.String(), PadraoAmplo: o.PadraoAmplo.String()})
		}
		out = append(out, d)
	}
	return out, nil
}

// grupoEditavel confere que o grupo é da empresa (a RLS esconde os de outra) e não é o de acesso total, que não tem escopo para configurar.
// Devolve as permissões do grupo, para quem muda o alcance provar que as tem (como em iam.SalvarGrupo).
func grupoEditavel(ctx context.Context, tx pgx.Tx, id uuid.UUID) ([]string, error) {
	var sistema bool
	var permissoes []string
	err := tx.QueryRow(ctx, `SELECT sistema, permissoes FROM grupos_acesso WHERE id = $1`, id).Scan(&sistema, &permissoes)
	if err == pgx.ErrNoRows {
		return nil, apperr.NotFound("Grupo")
	}
	if err != nil {
		return nil, err
	}
	if sistema {
		return nil, apperr.Conflict("O grupo de acesso total não tem escopo para configurar: o acesso é total.")
	}
	return permissoes, nil
}

// semEscalarAlcance é a trava de escalada do alcance (a mesma ideia de perms.PodeConceder): quem edita não muda o alcance de um grupo cujas
// permissões não tem, nem dá a um grupo (o dele inclusive) um alcance maior do que o seu no domínio. Sem ela, quem tem só config.grupos
// trocaria «só os meus» por «todos» e passaria por cima de vendas.comissoes.todos, rotas.ver etc. Quem já enxerga «loja» ou mais não é cortado
// (loja e empresa valem o mesmo para o motor), e a regra que o grupo já tem e segue igual não conta como ampliação.
func semEscalarAlcance(ctx context.Context, tx pgx.Tx, permissoesDoGrupo []string, novas, atuais []EscopoRegra) error {
	if !perms.PodeConceder(ctx, permissoesDoGrupo) {
		return apperr.Forbidden("Você não tem todas as permissões deste grupo, então não pode alterar o alcance dele.")
	}
	jaTem := map[string]string{}
	for _, r := range atuais {
		jaTem[r.Dominio+"/"+r.Operacao] = r.Nivel
	}
	for _, r := range novas {
		if jaTem[r.Dominio+"/"+r.Operacao] == r.Nivel {
			continue
		}
		nivel, _ := acesso.NivelDoTexto(r.Nivel)
		op := acesso.Operacao(r.Operacao)
		if op == acesso.OpEditar && r.Dominio == string(acesso.DomEntregas) {
			op = acesso.OpOperar // a linha «editar» das entregas é «operar a carga»
		}
		meu, ok, err := acesso.NivelEfetivo(ctx, tx, acesso.Dominio(r.Dominio), op)
		if err != nil {
			return err
		}
		if !ok || meu >= acesso.NivelLoja || nivel <= meu {
			continue
		}
		rotulo := r.Dominio
		if info, ok := acesso.InfoDoEscopo(acesso.Dominio(r.Dominio)); ok {
			rotulo = info.Rotulo
		}
		return apperr.Forbidden("Seu alcance em " + rotulo + " é «" + meu.String() + "»: você não pode dar a um grupo um alcance maior que o seu.")
	}
	return nil
}

// EscoposDoGrupo devolve as regras de escopo gravadas para o grupo.
func (s *Service) EscoposDoGrupo(ctx context.Context, grupo uuid.UUID) (EscoposGrupo, error) {
	if err := perms.Require(ctx, permEscopos); err != nil {
		return EscoposGrupo{}, err
	}
	out := EscoposGrupo{GrupoID: grupo, Regras: []EscopoRegra{}}
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		if _, err := grupoEditavel(ctx, tx, grupo); err != nil {
			return err
		}
		regras, err := lerRegrasDoGrupo(ctx, tx, grupo)
		out.Regras = regras
		return err
	})
	return out, err
}

func lerRegrasDoGrupo(ctx context.Context, tx pgx.Tx, grupo uuid.UUID) ([]EscopoRegra, error) {
	rows, err := tx.Query(ctx, `SELECT dominio, operacao, nivel FROM escopos_registro
		WHERE sujeito_tipo = 'grupo' AND sujeito_id = $1 AND papel_regra = 'concede' AND operacao IN ('ver', 'editar') ORDER BY dominio, operacao`, grupo)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowToStructByPos[EscopoRegra])
}

// SalvarEscoposDoGrupo troca as regras do grupo. «editar» grava também «excluir» no mesmo nível (a tela tem uma linha só para escrever).
// Domínio, operação e nível fora do catálogo respondem 422; o grupo é conferido na empresa (RLS).
func (s *Service) SalvarEscoposDoGrupo(ctx context.Context, grupo uuid.UUID, in EscoposGrupoInput) (EscoposGrupo, error) {
	if err := perms.Require(ctx, permEscopos); err != nil {
		return EscoposGrupo{}, err
	}
	f := apperr.Fields{}
	vistos := map[string]bool{}
	for _, r := range in.Regras {
		campo := "regras"
		info, ok := acesso.InfoDoEscopo(acesso.Dominio(r.Dominio))
		nivel, okNivel := acesso.NivelDoTexto(r.Nivel)
		switch {
		case !ok:
			f.Add(campo, "Domínio desconhecido: "+r.Dominio+".")
		case r.Operacao != string(acesso.OpVer) && r.Operacao != string(acesso.OpEditar):
			f.Add(campo, "Use «ver» ou «editar» como operação.")
		case !info.AceitaOperacao(acesso.Operacao(r.Operacao)):
			f.Add(campo, info.Rotulo+" não tem a operação «"+r.Operacao+"».")
		case !okNivel || (nivel != acesso.NivelNada && !info.Aceita(nivel)):
			f.Add(campo, info.Rotulo+" não aceita o nível «"+r.Nivel+"».")
		case vistos[r.Dominio+"/"+r.Operacao]:
			f.Add(campo, "Há duas regras para "+info.Rotulo+" («"+r.Operacao+"»).")
		}
		vistos[r.Dominio+"/"+r.Operacao] = true
	}
	if err := f.Err(); err != nil {
		return EscoposGrupo{}, err
	}
	var out EscoposGrupo
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		permissoesDoGrupo, err := grupoEditavel(ctx, tx, grupo)
		if err != nil {
			return err
		}
		atuais, err := lerRegrasDoGrupo(ctx, tx, grupo)
		if err != nil {
			return err
		}
		if err := semEscalarAlcance(ctx, tx, permissoesDoGrupo, in.Regras, atuais); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `DELETE FROM escopos_registro WHERE sujeito_tipo = 'grupo' AND sujeito_id = $1 AND papel_regra = 'concede'`, grupo); err != nil {
			return err
		}
		for _, r := range in.Regras {
			ops := []string{r.Operacao}
			if r.Operacao == string(acesso.OpEditar) && r.Dominio != string(acesso.DomEntregas) {
				ops = append(ops, string(acesso.OpExcluir)) // editar e excluir andam juntos na tela; entregas só opera
			}
			for _, op := range ops {
				if _, err := tx.Exec(ctx, `INSERT INTO escopos_registro (sujeito_tipo, sujeito_id, dominio, operacao, nivel, papel_regra)
					VALUES ('grupo', $1, $2, $3, $4, 'concede')`, grupo, r.Dominio, op, r.Nivel); err != nil {
					return err
				}
			}
		}
		regras, err := lerRegrasDoGrupo(ctx, tx, grupo)
		if err != nil {
			return err
		}
		out = EscoposGrupo{GrupoID: grupo, Regras: regras}
		resumo := make([]string, 0, len(in.Regras))
		for _, r := range in.Regras {
			resumo = append(resumo, r.Dominio+"/"+r.Operacao+"="+r.Nivel)
		}
		sort.Strings(resumo)
		return audit.Log(ctx, tx, entidadeGrupoAcesso, grupo, "escopos_alterados", map[string]any{"regras": resumo})
	})
	return out, err
}

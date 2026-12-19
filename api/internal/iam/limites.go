package iam

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/shopspring/decimal"

	"nitrous/api/internal/platform/acesso"
	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/audit"
	"nitrous/api/internal/platform/authctx"
	"nitrous/api/internal/platform/db"
	"nitrous/api/internal/platform/num"
	"nitrous/api/internal/platform/perms"
	"nitrous/api/internal/platform/texto"
)

// Limites de valor (PERM-08, docs/modulos/permissoes-v2.md §5.4 e §10): o editor de limites por empresa, loja, grupo e pessoa e a visão
// «efetivo e origem». A álgebra mora em platform/acesso (limites.go); aqui só ficam as regras de poder, a validação e a transação. O que
// o sistema confere hoje (desconto no pedido e alçada) continua lendo as colunas de hoje em compat; nos módulos em modo «ativo» lê o que
// se configura aqui (ver acesso.LimiteEmVigor).

const (
	codigoLimiteLegado = "limite_legado"
	msgLimiteDesconto  = "O desconto máximo desta pessoa vem do cadastro do funcionário. Altere por lá: o limite daqui acompanha."
	msgLimiteAlcada    = "Este valor vem da Alçada (Configurações). Altere por lá: o limite daqui acompanha. Para cortar, use um «teto»."
)

// AcessoLimiteLinha é um limite configurado.
type AcessoLimiteLinha struct {
	ID           uuid.UUID `json:"id"`
	Chave        string    `json:"chave"`
	Nome         string    `json:"nome"`
	Unidade      string    `json:"unidade"`
	PapelRegra   string    `json:"papel_regra" enum:"valor,padrao,teto"`
	LivreAte     *string   `json:"livre_ate" doc:"Livre até este valor (vazio = sem limite). Nas chaves «min» é o menor valor livre"`
	Teto         *string   `json:"teto" doc:"Com aprovação até este valor; acima é negado (vazio = sem teto)"`
	Legado       bool      `json:"legado" doc:"Espelho do cadastro antigo (desconto máximo do funcionário, alçada): só leitura aqui"`
	AtualizadoEm time.Time `json:"atualizado_em"`
}

// AcessoLimitesSujeito são os limites de um sujeito (a empresa, uma loja, um grupo ou uma pessoa).
type AcessoLimitesSujeito struct {
	SujeitoTipo string              `json:"sujeito_tipo" enum:"empresa,loja,grupo,usuario"`
	SujeitoID   uuid.UUID           `json:"sujeito_id" doc:"Na empresa, o id da própria empresa"`
	Nome        string              `json:"nome"`
	Modos       map[string]string   `json:"modos" doc:"Modo do motor por módulo na empresa (só os que não são compat): os limites só valem nos módulos «ativo»"`
	Limites     []AcessoLimiteLinha `json:"limites"`
}

// AcessoLimiteEntrada é um limite pedido.
type AcessoLimiteEntrada struct {
	Chave      string  `json:"chave" minLength:"3" maxLength:"90" doc:"Chave do catálogo de limites (só as numéricas que o sistema já confere)"`
	PapelRegra string  `json:"papel_regra" enum:"valor,padrao,teto" doc:"valor: pessoa e grupo; padrao ou teto: empresa e loja; teto: grupo de restrição"`
	LivreAte   *string `json:"livre_ate,omitempty" required:"false" maxLength:"24"`
	Teto       *string `json:"teto,omitempty" required:"false" maxLength:"24"`
}

// AcessoLimitesInput troca os limites configurados de um sujeito pela lista (vazia = nenhum). Os que vêm do cadastro antigo ficam como estão.
type AcessoLimitesInput struct {
	SujeitoTipo string                `json:"sujeito_tipo" enum:"empresa,loja,grupo,usuario"`
	SujeitoID   *uuid.UUID            `json:"sujeito_id,omitempty" required:"false" doc:"Obrigatório para loja, grupo e pessoa; na empresa fica vazio"`
	Limites     []AcessoLimiteEntrada `json:"limites" maxItems:"200"`
}

// AcessoLimiteEfetivoLinha é um limite de uma pessoa: o que vale, o que foi configurado e de onde vem.
type AcessoLimiteEfetivoLinha struct {
	Chave     string `json:"chave"`
	Nome      string `json:"nome"`
	Unidade   string `json:"unidade"`
	Direcao   string `json:"direcao" enum:"max,min"`
	Exclusivo bool   `json:"exclusivo" doc:"A aprovação começa no próprio valor (alçada)"`
	Modo      string `json:"modo" enum:"compat,sombra,ativo" doc:"Modo do módulo da chave na empresa"`
	EmVigor   bool   `json:"em_vigor" doc:"A configuração nova já vale (módulo ativo); senão vale a regra de hoje, em «hoje_*»"`
	// O que a configuração nova dá (vale só com EmVigor).
	Livre      *string             `json:"livre" doc:"Livre até (vazio = sem limite)"`
	Teto       *string             `json:"teto" doc:"Com aprovação até (vazio = sem teto)"`
	FonteLivre acesso.FonteLimite  `json:"fonte_livre"`
	FonteTeto  acesso.FonteLimite  `json:"fonte_teto"`
	CortadoPor *acesso.FonteLimite `json:"cortado_por,omitempty" doc:"O teto (loja, empresa ou restrição) que baixou o valor"`
	// O que vale hoje, antes do módulo ser ativado: só o cadastro antigo (desconto máximo, alçada).
	HojeLivre *string `json:"hoje_livre" doc:"O que vale hoje pela regra atual (vazio = sem limite)"`
	HojeTeto  *string `json:"hoje_teto"`
	Aplicada  bool    `json:"aplicada" doc:"O sistema já confere esta chave"`
}

// AcessoLimitesEfetivos são os limites efetivos de uma pessoa (e loja).
type AcessoLimitesEfetivos struct {
	PessoaID uuid.UUID                  `json:"pessoa_id"`
	Pessoa   string                     `json:"pessoa"`
	LojaID   *uuid.UUID                 `json:"loja_id"`
	Modos    map[string]string          `json:"modos"`
	Linhas   []AcessoLimiteEfetivoLinha `json:"linhas"`
}

func decTexto(d *decimal.Decimal) *string {
	if d == nil {
		return nil
	}
	s := d.String()
	return &s
}

func (s *Service) modosVisiveis(ctx context.Context) map[string]string {
	out := map[string]string{}
	for k, v := range authctx.Atual(ctx).AcessoModos {
		if acesso.Modo(v) != acesso.ModoCompat {
			out[k] = v
		}
	}
	return out
}

// CatalogoLimites devolve as chaves de limite (a tela monta o editor por aqui).
func (s *Service) CatalogoLimites(ctx context.Context) ([]acesso.ChaveLimite, error) {
	if err := s.exigirAdministrarAcesso(ctx); err != nil {
		return nil, err
	}
	return acesso.CatalogoLimites(), nil
}

// sujeitoLimite confere que o sujeito é da empresa e devolve o id (o da própria empresa, quando for ela) e o nome.
func sujeitoLimite(ctx context.Context, tx pgx.Tx, tipo string, id *uuid.UUID) (uuid.UUID, string, string, error) {
	p := authctx.Atual(ctx)
	f := apperr.Fields{}
	switch tipo {
	case acesso.SujeitoEmpresa:
		return p.TenantID, "Empresa", "", nil
	case acesso.SujeitoLoja, acesso.SujeitoGrupo, acesso.SujeitoUsuario:
		if id == nil || *id == uuid.Nil {
			f.Add("sujeito_id", "Escolha a loja, o grupo ou a pessoa.")
			return uuid.Nil, "", "", f.Err()
		}
		entidade, tabela, msg := db.Lojas, "lojas", "A loja não existe."
		switch tipo {
		case acesso.SujeitoGrupo:
			entidade, tabela, msg = db.GruposAcesso, "grupos_acesso", "O grupo não existe."
		case acesso.SujeitoUsuario:
			entidade, tabela, msg = db.UsuariosComInativos, "users", "A pessoa não existe."
		}
		if err := db.ConferirIds(ctx, tx, f, "sujeito_id", entidade, msg, *id); err != nil {
			return uuid.Nil, "", "", err
		}
		if err := f.Err(); err != nil {
			return uuid.Nil, "", "", err
		}
		var nome, tipoGrupo string
		var err error
		if tabela == "grupos_acesso" {
			err = tx.QueryRow(ctx, `SELECT nome, tipo FROM grupos_acesso WHERE id = $1`, *id).Scan(&nome, &tipoGrupo)
		} else {
			err = tx.QueryRow(ctx, `SELECT nome FROM `+tabela+` WHERE id = $1`, *id).Scan(&nome) // x:ok confere: tabela é uma das três constantes acima; o id já passou por ConferirIds
		}
		return *id, nome, tipoGrupo, err
	}
	f.Add("sujeito_tipo", "Escolha empresa, loja, grupo ou pessoa.")
	return uuid.Nil, "", "", f.Err()
}

// ListarLimites lê os limites configurados de um sujeito.
func (s *Service) ListarLimites(ctx context.Context, tipo string, id *uuid.UUID) (AcessoLimitesSujeito, error) {
	if err := s.exigirAdministrarAcesso(ctx); err != nil {
		return AcessoLimitesSujeito{}, err
	}
	var out AcessoLimitesSujeito
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		var err error
		out, err = lerLimitesSujeito(ctx, tx, tipo, id)
		return err
	})
	return out, err
}

func lerLimitesSujeito(ctx context.Context, tx pgx.Tx, tipo string, id *uuid.UUID) (AcessoLimitesSujeito, error) {
	sid, nome, _, err := sujeitoLimite(ctx, tx, tipo, id)
	out := AcessoLimitesSujeito{SujeitoTipo: tipo, SujeitoID: sid, Nome: nome, Modos: map[string]string{}, Limites: []AcessoLimiteLinha{}}
	if err != nil {
		return out, err
	}
	for k, v := range authctx.Atual(ctx).AcessoModos {
		if acesso.Modo(v) != acesso.ModoCompat {
			out.Modos[k] = v
		}
	}
	rows, err := tx.Query(ctx, `SELECT id, chave, papel_regra, livre_ate, teto, origem = 'legado', atualizado_em FROM limites
		WHERE sujeito_tipo = $1 AND sujeito_id = $2 ORDER BY chave, papel_regra`, tipo, sid)
	if err != nil {
		return out, err
	}
	linhas, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (AcessoLimiteLinha, error) {
		var l AcessoLimiteLinha
		var livre, teto *decimal.Decimal
		err := r.Scan(&l.ID, &l.Chave, &l.PapelRegra, &livre, &teto, &l.Legado, &l.AtualizadoEm)
		l.LivreAte, l.Teto = decTexto(livre), decTexto(teto)
		return l, err
	})
	if err != nil {
		return out, err
	}
	for _, l := range linhas {
		if info, ok := acesso.InfoLimite(l.Chave); ok {
			l.Nome, l.Unidade = info.Nome, info.Unidade
		}
		out.Limites = append(out.Limites, l)
	}
	return out, nil
}

// papelValido diz se o papel da linha serve ao sujeito (o CHECK do banco repete a regra) e, no grupo, ao tipo dele: só a restrição tem teto,
// e a restrição só tem teto.
func papelValido(tipo, tipoGrupo, papel string) bool {
	switch tipo {
	case acesso.SujeitoEmpresa, acesso.SujeitoLoja:
		return papel == acesso.PapelPadrao || papel == acesso.PapelTeto
	case acesso.SujeitoGrupo:
		if tipoGrupo == string(acesso.TipoRestricao) {
			return papel == acesso.PapelTeto
		}
		return papel == acesso.PapelValor
	case acesso.SujeitoUsuario:
		return papel == acesso.PapelValor
	}
	return false
}

// legadoDoSlot diz se a linha é a que o cadastro antigo mantém por gatilho (única escritora): desconto máximo do funcionário (pessoa,
// «valor») e a alçada (empresa e loja, «padrao»). Aqui ninguém grava neles; o editor manda a pessoa para a tela de origem.
func legadoDoSlot(tipo, papel, chave string) string {
	info, ok := acesso.InfoLimite(chave)
	if !ok || info.Legado == "" {
		return ""
	}
	switch {
	case chave == acesso.LimiteDescontoPedido && tipo == acesso.SujeitoUsuario && papel == acesso.PapelValor:
		return msgLimiteDesconto
	case chave != acesso.LimiteDescontoPedido && (tipo == acesso.SujeitoEmpresa || tipo == acesso.SujeitoLoja) && papel == acesso.PapelPadrao:
		return msgLimiteAlcada
	}
	return ""
}

func lerFaixa(f apperr.Fields, campo string, v *string) *decimal.Decimal {
	if v == nil || strings.TrimSpace(*v) == "" {
		return nil
	}
	d := num.Dec(f, campo, *v)
	if d.Exponent() < -4 {
		f.Add(campo, "Use no máximo 4 casas decimais.")
	}
	return &d
}

// SalvarLimites troca os limites configurados de um sujeito. Regras:
//   - exige config.grupos; ninguém altera os próprios limites (invariante 4 do §5.6, 403 acesso_proprio) e quem altera os de uma pessoa
//     precisa ter poder sobre ela (a mesma regra de trocar o grupo);
//   - só chaves numéricas que o sistema já confere; o papel precisa servir ao sujeito (empresa e loja: padrão ou teto; grupo de restrição: só
//     teto; demais grupos e pessoa: valor); faixas invertidas, negativas e percentual acima de 100 são recusados;
//   - as linhas que o cadastro antigo mantém (desconto máximo, alçada) não se gravam aqui (409 limite_legado).
func (s *Service) SalvarLimites(ctx context.Context, in AcessoLimitesInput) (AcessoLimitesSujeito, error) {
	var out AcessoLimitesSujeito
	if err := s.exigirAdministrarAcesso(ctx); err != nil {
		return out, err
	}
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		sid, _, tipoGrupo, err := sujeitoLimite(ctx, tx, in.SujeitoTipo, in.SujeitoID)
		if err != nil {
			return err
		}
		if in.SujeitoTipo == acesso.SujeitoUsuario {
			if err := guardaAcessoPessoa(ctx, tx, sid); err != nil {
				return err
			}
		}
		if f := (apperr.Fields{}); !texto.CabeLista(f, "limites", len(in.Limites), 200, "A lista de limites") {
			return f.Err()
		}
		f := apperr.Fields{}
		type novo struct {
			e           AcessoLimiteEntrada
			livre, teto *decimal.Decimal
		}
		var novos []novo
		vistos := map[string]bool{}
		for i, e := range in.Limites {
			campo := fmt.Sprintf("limites[%d]", i)
			info, ok := acesso.InfoLimite(e.Chave)
			switch {
			case !ok:
				f.Add(campo+".chave", "Limite desconhecido: "+e.Chave+".")
				continue
			case !info.Editavel:
				f.Add(campo+".chave", info.Nome+" ainda não vale no sistema: a tela chega com as próximas etapas.")
				continue
			case !papelValido(in.SujeitoTipo, tipoGrupo, e.PapelRegra):
				f.Add(campo+".papel_regra", "Este papel não serve a este sujeito: empresa e loja têm padrão ou teto; grupo de restrição só tem teto; grupo e pessoa têm valor.")
				continue
			case vistos[e.Chave+"|"+e.PapelRegra]:
				f.Add(campo+".chave", "Cada limite aparece uma vez só.")
				continue
			}
			vistos[e.Chave+"|"+e.PapelRegra] = true
			if msg := legadoDoSlot(in.SujeitoTipo, e.PapelRegra, e.Chave); msg != "" {
				return apperr.ConflictCode(codigoLimiteLegado, msg)
			}
			livre, teto := lerFaixa(f, campo+".livre_ate", e.LivreAte), lerFaixa(f, campo+".teto", e.Teto)
			if livre == nil && teto == nil {
				f.Add(campo+".livre_ate", "Informe o valor livre, o teto ou os dois; para tirar o limite, tire a linha.")
				continue
			}
			if c, msg := acesso.ValidarFaixa(info, livre, teto); c != "" {
				f.Add(campo+"."+c, msg)
				continue
			}
			novos = append(novos, novo{e, livre, teto})
		}
		if err := f.Err(); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtext('limites'), hashtext(app_tenant()::text))`); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `DELETE FROM limites WHERE sujeito_tipo = $1 AND sujeito_id = $2 AND origem = 'manual'`, in.SujeitoTipo, sid); err != nil {
			return err
		}
		por := authctx.Atual(ctx).UserID
		for _, n := range novos {
			if _, err := tx.Exec(ctx, `INSERT INTO limites (tenant_id, sujeito_tipo, sujeito_id, chave, papel_regra, livre_ate, teto, por_id)
				VALUES (app_tenant(), $1, $2, $3, $4, $5, $6, $7)`, in.SujeitoTipo, sid, n.e.Chave, n.e.PapelRegra, n.livre, n.teto, num.UUIDOuNil(por)); err != nil {
				return err
			}
		}
		chaves := make([]string, 0, len(novos))
		for _, n := range novos {
			chaves = append(chaves, n.e.Chave+":"+n.e.PapelRegra)
		}
		slices.Sort(chaves)
		if err := audit.Log(ctx, tx, "limites", sid, "limites_alterados", map[string]any{"sujeito_tipo": in.SujeitoTipo, "limites": chaves}); err != nil {
			return err
		}
		if in.SujeitoTipo == acesso.SujeitoUsuario {
			if err := alertarAcessoPessoa(ctx, tx, sid, "limites"); err != nil {
				return err
			}
		}
		out, err = lerLimitesSujeito(ctx, tx, in.SujeitoTipo, in.SujeitoID)
		return err
	})
	return out, err
}

// LimitesEfetivosPessoa devolve os limites efetivos de uma pessoa (e de uma loja, se informada), com a origem de cada número.
func (s *Service) LimitesEfetivosPessoa(ctx context.Context, id uuid.UUID, loja *uuid.UUID) (AcessoLimitesEfetivos, error) {
	if err := s.exigirAdministrarAcesso(ctx); err != nil {
		return AcessoLimitesEfetivos{}, err
	}
	return s.limitesEfetivos(ctx, id, loja, false)
}

// MeusLimites devolve os limites efetivos de quem pergunta (a pessoa logada, o dono da chave de API ou o usuário do OAuth). A chave de API
// vale os limites de quem a criou. Não exige permissão: é só o que vale para si.
func (s *Service) MeusLimites(ctx context.Context, loja *uuid.UUID) (AcessoLimitesEfetivos, error) {
	dono := authctx.Atual(ctx).DonoID()
	if dono == uuid.Nil {
		return AcessoLimitesEfetivos{}, apperr.Forbidden("Este acesso não tem pessoa por trás: não há limites para mostrar.")
	}
	return s.limitesEfetivos(ctx, dono, loja, true)
}

func (s *Service) limitesEfetivos(ctx context.Context, id uuid.UUID, loja *uuid.UUID, proprio bool) (AcessoLimitesEfetivos, error) {
	p := authctx.Atual(ctx)
	out := AcessoLimitesEfetivos{PessoaID: id, LojaID: loja, Modos: s.modosVisiveis(ctx), Linhas: []AcessoLimiteEfetivoLinha{}}
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		var nome string
		if err := tx.QueryRow(ctx, `SELECT nome FROM users WHERE id = $1`, id).Scan(&nome); err != nil {
			if err == pgx.ErrNoRows {
				return apperr.NotFound("Pessoa")
			}
			return err
		}
		out.Pessoa = nome
		lojaID := uuid.Nil
		if loja != nil {
			lojaID = *loja
			if proprio {
				if err := perms.RequireLoja(ctx, tx, lojaID); err != nil {
					return err
				}
			}
			f := apperr.Fields{}
			if err := db.ConferirIds(ctx, tx, f, "loja_id", db.Lojas, "A loja não existe.", lojaID); err != nil {
				return err
			}
			if err := f.Err(); err != nil {
				return err
			}
		}
		agora := s.Now()
		e, err := acesso.LerEntradaLimite(ctx, tx, p.TenantID, id, lojaID, nil, agora)
		if err != nil {
			return err
		}
		hoje := e.SoLegado()
		for _, info := range acesso.CatalogoLimites() {
			if info.Tipo != acesso.TipoLimiteNumero {
				continue
			}
			novo, antigo := acesso.ResolverLimite(e, info), acesso.ResolverLimite(hoje, info)
			modo := acesso.ModoDoLimite(p.AcessoModos, info.Chave)
			l := AcessoLimiteEfetivoLinha{Chave: info.Chave, Nome: info.Nome, Unidade: info.Unidade, Direcao: string(info.Direcao), Exclusivo: info.Exclusivo, Modo: string(modo),
				EmVigor: modo == acesso.ModoAtivo, Livre: decTexto(novo.Livre), Teto: decTexto(novo.Teto), FonteLivre: novo.FonteLivre, FonteTeto: novo.FonteTeto, CortadoPor: novo.CortadoPor,
				HojeLivre: decTexto(antigo.Livre), HojeTeto: decTexto(antigo.Teto), Aplicada: info.Aplicada}
			if err := s.nomearFonte(ctx, tx, &l.FonteLivre, nome); err != nil {
				return err
			}
			if err := s.nomearFonte(ctx, tx, &l.FonteTeto, nome); err != nil {
				return err
			}
			if l.CortadoPor != nil {
				c := *l.CortadoPor
				if err := s.nomearFonte(ctx, tx, &c, nome); err != nil {
					return err
				}
				l.CortadoPor = &c
			}
			out.Linhas = append(out.Linhas, l)
		}
		return nil
	})
	return out, err
}

// nomearFonte completa o nome da origem (a empresa, a loja ou a pessoa); o do grupo já vem da resolução.
func (s *Service) nomearFonte(ctx context.Context, tx pgx.Tx, f *acesso.FonteLimite, pessoa string) error {
	switch {
	case f.Nome != "":
	case f.Tipo == "empresa":
		f.Nome = "Empresa"
	case f.Tipo == "usuario":
		f.Nome = pessoa
	case f.Tipo == "loja" && f.ID != uuid.Nil:
		nome, _, err := db.NomeDe(ctx, tx, "lojas", f.ID)
		if err != nil {
			return err
		}
		f.Nome = nome
	}
	return nil
}

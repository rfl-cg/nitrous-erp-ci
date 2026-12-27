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
	"nitrous/api/internal/platform/acesso/consumo"
	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/audit"
	"nitrous/api/internal/platform/authctx"
	"nitrous/api/internal/platform/br"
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
	codigoLimiteAcima  = "limite_acima_do_seu"
	msgLimiteDesconto  = "O desconto máximo desta pessoa vem do cadastro do funcionário. Altere no cadastro; este limite é atualizado automaticamente."
	msgLimiteAlcada    = "Este valor vem da Alçada (Configurações). Altere na Alçada; este limite é atualizado automaticamente. Para restringir, use um «teto»."
)

// AcessoLimiteLinha é um limite configurado.
type AcessoLimiteLinha struct {
	ID           uuid.UUID   `json:"id"`
	Chave        string      `json:"chave"`
	Nome         string      `json:"nome"`
	Unidade      string      `json:"unidade"`
	PapelRegra   string      `json:"papel_regra" enum:"valor,padrao,teto"`
	LivreAte     *string     `json:"livre_ate" doc:"Valor livre máximo (vazio: sem limite). Nas chaves «min» é o menor valor livre"`
	Teto         *string     `json:"teto" doc:"Com aprovação até este valor; acima é negado (vazio: sem teto)"`
	Permitidos   []uuid.UUID `json:"permitidos,omitempty" required:"false" doc:"Chaves de conjunto: ids livres (no piso de preço, a tabela do piso)"`
	ComAprovacao []uuid.UUID `json:"com_aprovacao,omitempty" required:"false" doc:"Chaves de conjunto: ids que exigem aprovação"`
	Legado       bool        `json:"legado" doc:"Espelho do cadastro antigo (desconto máximo do funcionário, alçada): somente leitura aqui"`
	AtualizadoEm time.Time   `json:"atualizado_em"`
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
	Chave      string  `json:"chave" minLength:"3" maxLength:"90" doc:"Chave do catálogo de limites (apenas as numéricas que o sistema já verifica)"`
	PapelRegra string  `json:"papel_regra" enum:"valor,padrao,teto" doc:"valor: pessoa e grupo; padrao ou teto: empresa e loja; teto: grupo de restrição"`
	LivreAte   *string `json:"livre_ate,omitempty" required:"false" maxLength:"24"`
	Teto       *string `json:"teto,omitempty" required:"false" maxLength:"24"`
	// Chaves de conjunto (formas e tabelas permitidas, tabela do piso): as listas no lugar das faixas
	Permitidos   []uuid.UUID `json:"permitidos,omitempty" required:"false" maxItems:"200"`
	ComAprovacao []uuid.UUID `json:"com_aprovacao,omitempty" required:"false" maxItems:"200"`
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
	Livre      *string             `json:"livre" doc:"Livre até (vazio: sem limite)"`
	Teto       *string             `json:"teto" doc:"Com aprovação até (vazio: sem teto)"`
	FonteLivre acesso.FonteLimite  `json:"fonte_livre"`
	FonteTeto  acesso.FonteLimite  `json:"fonte_teto"`
	CortadoPor *acesso.FonteLimite `json:"cortado_por,omitempty" doc:"O teto (loja, empresa ou restrição) que baixou o valor"`
	// O que vale hoje, antes do módulo ser ativado: só o cadastro antigo (desconto máximo, alçada).
	HojeLivre *string `json:"hoje_livre" doc:"Valor vigente pela regra atual (vazio: sem limite)"`
	HojeTeto  *string `json:"hoje_teto"`
	Aplicada  bool    `json:"aplicada" doc:"O sistema já confere esta chave"`
	// Usado é o quanto do teto do dia ou do mês já foi consumido (PERM-30). Só no «meus limites», nas chaves acumuladas.
	Usado *string `json:"usado,omitempty" required:"false" doc:"Valor já usado no período do limite (dia ou mês); apenas nas chaves acumuladas e apenas para quem consulta os próprios limites"`
	// custo-58: o que já foi usado do teto de compras muda do total de cada compra, de onde se tira o custo.
	TemSaldo *bool `json:"tem_saldo,omitempty" required:"false" doc:"Vem no lugar de «usado» nos tetos de compra de usuários com o custo oculto: se ainda há saldo livre no período"`
	// Chaves de conjunto: o que vale (restrito = nem tudo é livre).
	Restrito     bool        `json:"restrito,omitempty" required:"false"`
	Permitidos   []uuid.UUID `json:"permitidos,omitempty" required:"false"`
	ComAprovacao []uuid.UUID `json:"com_aprovacao,omitempty" required:"false"`
}

// AcessoLimitesEfetivos são os limites efetivos de uma pessoa (e loja).
type AcessoLimitesEfetivos struct {
	PessoaID uuid.UUID                  `json:"pessoa_id"`
	Pessoa   string                     `json:"pessoa"`
	LojaID   *uuid.UUID                 `json:"loja_id"`
	Modos    map[string]string          `json:"modos"`
	Linhas   []AcessoLimiteEfetivoLinha `json:"linhas"`
	// PERM-16b: só nos próprios limites e com o crédito ligado
	Creditos []consumo.CreditoPre `json:"creditos,omitempty" required:"false" doc:"Crédito de aprovação pré-autorizado que você ainda pode usar"`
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
		out, err = s.lerLimitesSujeito(ctx, tx, tipo, id)
		return err
	})
	return out, err
}

func (s *Service) lerLimitesSujeito(ctx context.Context, tx pgx.Tx, tipo string, id *uuid.UUID) (AcessoLimitesSujeito, error) {
	sid, nome, _, err := sujeitoLimite(ctx, tx, tipo, id)
	out := AcessoLimitesSujeito{SujeitoTipo: tipo, SujeitoID: sid, Nome: nome, Modos: s.modosVisiveis(ctx), Limites: []AcessoLimiteLinha{}}
	if err != nil {
		return out, err
	}
	rows, err := tx.Query(ctx, `SELECT id, chave, papel_regra, livre_ate, teto, origem = 'legado', atualizado_em, lista_livre, lista_aprovacao FROM limites
		WHERE sujeito_tipo = $1 AND sujeito_id = $2 ORDER BY chave, papel_regra`, tipo, sid)
	if err != nil {
		return out, err
	}
	linhas, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (AcessoLimiteLinha, error) {
		var l AcessoLimiteLinha
		var livre, teto *decimal.Decimal
		err := r.Scan(&l.ID, &l.Chave, &l.PapelRegra, &livre, &teto, &l.Legado, &l.AtualizadoEm, &l.Permitidos, &l.ComAprovacao)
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

func simOuNao(d *decimal.Decimal) bool {
	return d == nil || d.IsZero() || d.Equal(decimal.NewFromInt(1))
}

// lerConjunto confere as listas de uma chave de conjunto: os ids são formas de pagamento ou tabelas de preço da empresa.
func lerConjunto(ctx context.Context, tx pgx.Tx, f apperr.Fields, campo string, info acesso.ChaveLimite, e AcessoLimiteEntrada) (ids, aprov []uuid.UUID, err error) {
	if e.LivreAte != nil || e.Teto != nil {
		f.Add(campo+".livre_ate", info.Nome+" usa as listas de permitidos, não valores.")
	}
	ids, aprov = semRepetir(e.Permitidos), semRepetir(e.ComAprovacao)
	if info.Chave == acesso.LimitePrecoMinTabela && (len(ids) != 1 || len(aprov) > 0) {
		f.Add(campo+".permitidos", "Escolha uma tabela para o piso.")
	}
	if len(ids)+len(aprov) == 0 {
		f.Add(campo+".permitidos", "Selecione o que será permitido; para remover o limite, remova a linha.")
	}
	entidade, msg := db.TabelasPreco, "A tabela de preço não existe."
	if info.Chave == acesso.LimiteFormas {
		entidade, msg = db.FormasPagamento, "A forma de pagamento não existe."
	}
	if err := db.ConferirIds(ctx, tx, f, campo+".permitidos", entidade, msg, ids...); err != nil {
		return nil, nil, err
	}
	if err := db.ConferirIds(ctx, tx, f, campo+".com_aprovacao", entidade, msg, aprov...); err != nil {
		return nil, nil, err
	}
	return ids, aprov, nil
}

// semRepetir tira os repetidos e nunca devolve nulo (lista vazia é «nada», nulo seria «tudo»).
func semRepetir(in []uuid.UUID) []uuid.UUID {
	out := []uuid.UUID{}
	for _, id := range in {
		if !slices.Contains(out, id) {
			out = append(out, id)
		}
	}
	return out
}

// confereConjunto recusa dar a alguém uma forma ou tabela que o próprio editor não tem (livre, ou com aprovação).
func (g *guardaLimites) confereConjunto(e AcessoLimiteEntrada, ids, aprov []uuid.UUID) error {
	if g.editor == uuid.Nil || e.PapelRegra == acesso.PapelTeto || ids == nil && aprov == nil {
		return nil
	}
	meu, info := g.conj[e.Chave], acesso.ChaveLimite{}
	info, _ = acesso.InfoLimite(e.Chave)
	if meu.SemLimite() {
		return nil
	}
	passa := false
	for _, id := range ids {
		passa = passa || meu.Classificar(id) != acesso.FaixaLivre
	}
	for _, id := range aprov {
		passa = passa || meu.Classificar(id) == acesso.FaixaNegado
	}
	if passa {
		return apperr.ForbiddenCode(codigoLimiteAcima, "Você não pode liberar acima do seu limite em «"+info.Nome+"». Solicite a quem tem um limite maior.")
	}
	return nil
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
//   - anti-escalada (invariante 4 e ameaça A1): quem edita não dá, a ninguém, um limite mais permissivo que o seu próprio efetivo (403
//     limite_acima_do_seu, na direção da chave) e não mexe, nos grupos de que faz parte nem na empresa e na loja que valem para si, de modo a
//     elevar o próprio limite efetivo (403 acesso_proprio). Quem tem «*» (o dono e o administrador principal) fica de fora, como na concessão
//     de permissões (perms.PodeConceder);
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
			ids, aprov  []uuid.UUID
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
				f.Add(campo+".chave", info.Nome+" ainda não está em vigor no sistema: a tela será disponibilizada nas próximas etapas.")
				continue
			case !papelValido(in.SujeitoTipo, tipoGrupo, e.PapelRegra):
				f.Add(campo+".papel_regra", "Este papel não se aplica a este tipo: empresa e loja têm padrão ou teto; grupo de restrição só tem teto; grupo e pessoa têm valor.")
				continue
			case vistos[e.Chave+"|"+e.PapelRegra]:
				f.Add(campo+".chave", "Cada limite aparece uma vez só.")
				continue
			}
			vistos[e.Chave+"|"+e.PapelRegra] = true
			if msg := legadoDoSlot(in.SujeitoTipo, e.PapelRegra, e.Chave); msg != "" {
				return apperr.ConflictCode(codigoLimiteLegado, msg)
			}
			if info.Tipo == acesso.TipoLimiteConjunto {
				ids, aprov, err := lerConjunto(ctx, tx, f, campo, info, e)
				if err != nil {
					return err
				}
				novos = append(novos, novo{e: e, ids: ids, aprov: aprov})
				continue
			}
			livre, teto := lerFaixa(f, campo+".livre_ate", e.LivreAte), lerFaixa(f, campo+".teto", e.Teto)
			if livre == nil && teto == nil {
				f.Add(campo+".livre_ate", "Informe o valor livre, o teto ou os dois; para remover o limite, remova a linha.")
				continue
			}
			if info.Tipo == acesso.TipoLimiteBooleano && !(simOuNao(livre) && simOuNao(teto)) {
				f.Add(campo+".livre_ate", "Use 1 (sim) ou 0 (não).")
				continue
			}
			if c, msg := acesso.ValidarFaixa(info, livre, teto); c != "" {
				f.Add(campo+"."+c, msg)
				continue
			}
			novos = append(novos, novo{e: e, livre: livre, teto: teto})
		}
		if err := f.Err(); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtext('limites'), hashtext(app_tenant()::text))`); err != nil {
			return err
		}
		guarda, err := s.novaGuardaLimites(ctx, tx, in.SujeitoTipo, sid)
		if err != nil {
			return err
		}
		for _, n := range novos {
			if err := guarda.confereValor(n.e, n.livre, n.teto); err != nil {
				return err
			}
			if err := guarda.confereConjunto(n.e, n.ids, n.aprov); err != nil {
				return err
			}
		}
		if _, err := tx.Exec(ctx, `DELETE FROM limites WHERE sujeito_tipo = $1 AND sujeito_id = $2 AND origem = 'manual'`, in.SujeitoTipo, sid); err != nil {
			return err
		}
		por := authctx.Atual(ctx).UserID
		for _, n := range novos {
			if _, err := tx.Exec(ctx, `INSERT INTO limites (tenant_id, sujeito_tipo, sujeito_id, chave, papel_regra, livre_ate, teto, por_id, lista_livre, lista_aprovacao)
				VALUES (app_tenant(), $1, $2, $3, $4, $5, $6, $7, $8, $9)`, in.SujeitoTipo, sid, n.e.Chave, n.e.PapelRegra, n.livre, n.teto, num.UUIDOuNil(por), n.ids, n.aprov); err != nil {
				return err
			}
		}
		if err := guarda.confereProprio(ctx, tx); err != nil {
			return err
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
		out, err = s.lerLimitesSujeito(ctx, tx, in.SujeitoTipo, in.SujeitoID)
		return err
	})
	return out, err
}

// guardaLimites é a anti-escalada do editor de limites (invariante 4 do §5.6, ameaça A1): guarda o limite efetivo de quem edita antes da
// gravação para conferir cada valor pedido e, depois, que o próprio limite não subiu. Sem editor-pessoa ou com «*», não confere nada.
type guardaLimites struct {
	s      *Service
	editor uuid.UUID
	loja   uuid.UUID
	antes  map[string]acesso.LimiteEfetivo
	conj   map[string]acesso.ConjuntoEfetivo
}

func (s *Service) novaGuardaLimites(ctx context.Context, tx pgx.Tx, tipo string, sujeito uuid.UUID) (*guardaLimites, error) {
	g := &guardaLimites{s: s, editor: authctx.Atual(ctx).DonoID()}
	if g.editor == uuid.Nil || perms.PodeConceder(ctx, []string{"*"}) {
		g.editor = uuid.Nil
		return g, nil
	}
	if tipo == acesso.SujeitoLoja {
		g.loja = sujeito
	}
	var err error
	if g.antes, err = g.efetivos(ctx, tx); err != nil {
		return g, err
	}
	g.conj, err = g.conjuntos(ctx, tx)
	return g, err
}

// conjuntos resolve as chaves de conjunto do editor.
func (g *guardaLimites) conjuntos(ctx context.Context, tx pgx.Tx) (map[string]acesso.ConjuntoEfetivo, error) {
	chaves := []string{acesso.LimiteFormas, acesso.LimiteTabelas}
	e, err := acesso.LerEntradaLimite(ctx, tx, authctx.Atual(ctx).TenantID, g.editor, g.loja, chaves, g.s.Now())
	if err != nil {
		return nil, err
	}
	out := map[string]acesso.ConjuntoEfetivo{}
	for _, k := range chaves {
		out[k] = acesso.ResolverConjunto(e, k)
	}
	return out, nil
}

// maisLargo diz se o conjunto novo deixa fazer algo que o antigo não deixava (livre, ou com aprovação).
func maisLargo(novo, antigo acesso.ConjuntoEfetivo) bool {
	switch {
	case antigo.SemLimite():
		return false
	case novo.SemLimite() || novo.TudoAprov && !antigo.TudoAprov:
		return true
	}
	for _, id := range novo.Livre {
		if antigo.Classificar(id) != acesso.FaixaLivre {
			return true
		}
	}
	for _, id := range novo.Aprovacao {
		if antigo.Classificar(id) == acesso.FaixaNegado {
			return true
		}
	}
	return false
}

// efetivos resolve todo o catálogo para o editor (a mesma resolução que a tela «efetivo e origem» e o modo ativo usam), na loja do sujeito.
func (g *guardaLimites) efetivos(ctx context.Context, tx pgx.Tx) (map[string]acesso.LimiteEfetivo, error) {
	return acesso.ResolverLimitesDaPessoa(ctx, tx, authctx.Atual(ctx).TenantID, g.editor, g.loja, nil, g.s.Now())
}

// descreverLimite escreve o limite efetivo em palavras: «livre até 10%, teto 20%».
func descreverLimite(info acesso.ChaveLimite, e acesso.LimiteEfetivo) string {
	valor := func(d decimal.Decimal) string {
		switch info.Unidade {
		case "%":
			return d.String() + "%"
		case "R$":
			return br.Reais(d)
		case acesso.UnidadeMicroUSD:
			return "US$ " + br.VirgulaDe(d.Shift(-6), 2)
		}
		return d.String()
	}
	var partes []string
	if e.Livre != nil {
		partes = append(partes, "livre até "+valor(*e.Livre))
	}
	if e.Teto != nil {
		partes = append(partes, "teto "+valor(*e.Teto))
	}
	if len(partes) == 0 {
		return "sem limite"
	}
	return strings.Join(partes, ", ")
}

// confereValor recusa um limite mais permissivo que o do editor (livre ou teto, na direção da chave). Linhas de «teto» só cortam: passam.
func (g *guardaLimites) confereValor(e AcessoLimiteEntrada, livre, teto *decimal.Decimal) error {
	meu, ok := g.antes[e.Chave]
	info, achou := acesso.InfoLimite(e.Chave)
	if g.editor == uuid.Nil || !ok || !achou || e.PapelRegra == acesso.PapelTeto {
		return nil
	}
	pedido := acesso.LimiteEfetivo{Chave: e.Chave, Direcao: info.Direcao, Livre: livre, Teto: teto}
	if livre == nil { // só o teto: o livre nunca passa dele (a mesma regra da resolução)
		pedido.Livre = teto
	}
	if _, permissivo := pedido.MaisRestritivoQue(meu); permissivo {
		return apperr.ForbiddenCode(codigoLimiteAcima, "Você não pode conceder um limite superior ao seu em «"+info.Nome+"» (o seu é "+descreverLimite(info, meu)+"). Solicite a quem tem um limite maior.")
	}
	return nil
}

// confereProprio recusa a alteração que, já gravada na transação, subiu o limite efetivo do próprio editor em qualquer chave: é o caso de
// um grupo de que ele faz parte, da empresa ou da loja que valem para ele (também ao tirar um teto). A transação desfaz tudo ao devolver o erro.
func (g *guardaLimites) confereProprio(ctx context.Context, tx pgx.Tx) error {
	if g.editor == uuid.Nil {
		return nil
	}
	depois, err := g.efetivos(ctx, tx)
	if err != nil {
		return err
	}
	conj, err := g.conjuntos(ctx, tx)
	if err != nil {
		return err
	}
	for _, info := range acesso.CatalogoLimites() {
		_, permissivo := depois[info.Chave].MaisRestritivoQue(g.antes[info.Chave])
		if permissivo || info.Tipo == acesso.TipoLimiteConjunto && info.Chave != acesso.LimitePrecoMinTabela && maisLargo(conj[info.Chave], g.conj[info.Chave]) {
			return apperr.ForbiddenCode(codigoAcessoProprio, "Esta alteração aumentaria o seu próprio limite em «"+info.Nome+"». "+msgAcessoProprio)
		}
	}
	return nil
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
		return AcessoLimitesEfetivos{}, apperr.Forbidden("Este acesso não está vinculado a uma pessoa: não há limites a exibir.")
	}
	return s.limitesEfetivos(ctx, dono, loja, true)
}

func (s *Service) limitesEfetivos(ctx context.Context, id uuid.UUID, loja *uuid.UUID, proprio bool) (AcessoLimitesEfetivos, error) {
	p := authctx.Atual(ctx)
	out := AcessoLimitesEfetivos{PessoaID: id, LojaID: loja, Modos: s.modosVisiveis(ctx), Linhas: []AcessoLimiteEfetivoLinha{}}
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		nome, achou, err := db.NomeDe(ctx, tx, "users", id)
		if err != nil {
			return err
		}
		if !achou {
			return apperr.NotFound("Pessoa")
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
			if info.Tipo == acesso.TipoLimiteConjunto && info.Chave != acesso.LimitePrecoMinTabela {
				c := acesso.ResolverConjunto(e, info.Chave)
				modo := acesso.ModoDaChave(p.AcessoModos, info.Chave)
				l := AcessoLimiteEfetivoLinha{Chave: info.Chave, Nome: info.Nome, Unidade: info.Unidade, Direcao: string(info.Direcao), Modo: string(modo), EmVigor: modo == acesso.ModoAtivo,
					FonteLivre: acesso.FonteLimite{Tipo: "nenhuma"}, FonteTeto: acesso.FonteLimite{Tipo: "nenhuma"},
					Aplicada: info.Aplicada, Restrito: !c.SemLimite(), Permitidos: c.Livre, ComAprovacao: c.Aprovacao}
				out.Linhas = append(out.Linhas, l)
				continue
			}
			if info.Tipo == acesso.TipoLimiteConjunto {
				continue
			}
			novo, antigo := acesso.ResolverLimite(e, info), acesso.ResolverLimite(hoje, info)
			modo := acesso.ModoDoLimite(p.AcessoModos, info.Chave)
			l := AcessoLimiteEfetivoLinha{Chave: info.Chave, Nome: info.Nome, Unidade: info.Unidade, Direcao: string(info.Direcao), Exclusivo: info.Exclusivo, Modo: string(modo),
				EmVigor: modo == acesso.ModoAtivo, Livre: decTexto(novo.Livre), Teto: decTexto(novo.Teto), FonteLivre: novo.FonteLivre, FonteTeto: novo.FonteTeto, CortadoPor: novo.CortadoPor,
				HojeLivre: decTexto(antigo.Livre), HojeTeto: decTexto(antigo.Teto), Aplicada: info.Aplicada}
			if info.Chave == acesso.LimiteAprovacaoValor { // PERM-13b: vale em qualquer modo, então o de hoje é o configurado
				l.EmVigor, l.HojeLivre, l.HojeTeto = true, l.Livre, l.Teto
			}
			if proprio && info.Acumula != "" && !strings.HasPrefix(info.Chave, "ia.") { // o gasto de IA tem o próprio ledger (meu_perfil_ia)
				usado, extra, err := consumo.LerConsumo(ctx, tx, id, info.Chave, br.HojeData())
				if err != nil {
					return err
				}
				if usadoOculto(ctx, info.Chave) {
					tem := temSaldo(novo.Livre, novo.Teto, usado, extra)
					l.TemSaldo = &tem
				} else {
					l.Usado = decTexto(&usado)
				}
			}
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
		if proprio {
			out.Creditos, err = consumo.MeusCreditos(ctx, tx, id)
			return err
		}
		return nil
	})
	return out, err
}

// usadoOculto: o uso do teto de compras (e o do teto de pagamentos, de quem não vê as contas a pagar, pela compra paga no ato) não sai
// para quem está com o custo oculto.
func usadoOculto(ctx context.Context, chave string) bool {
	return acesso.CustoOculto(ctx) && (chave == consumo.ComprasMes || chave == consumo.PagamentosDia && !perms.Has(ctx, "financeiro.pagar.ver"))
}

// temSaldo diz se ainda cabe alguma coisa no limite livre (sem ele, no máximo), contando o extra já aprovado.
func temSaldo(livre, teto *decimal.Decimal, usado, extra decimal.Decimal) bool {
	switch {
	case livre != nil:
		return usado.LessThan(livre.Add(extra))
	case teto != nil:
		return usado.LessThan(*teto)
	}
	return true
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

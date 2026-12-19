package iam

// Campos sensíveis (PERM-17, docs/modulos/permissoes-v2.md §13): o editor dos modos por empresa, grupo e pessoa. A combinação e o
// moldador moram em platform/acesso (campos.go, moldar.go); aqui só ficam as regras de poder, a validação e a transação.

import (
	"context"
	"fmt"
	"net/http"
	"slices"

	"github.com/danielgtaylor/huma/v2"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"nitrous/api/internal/platform/acesso"
	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/audit"
	"nitrous/api/internal/platform/authctx"
	"nitrous/api/internal/platform/httpapi"
	"nitrous/api/internal/platform/num"
	"nitrous/api/internal/platform/perms"
	"nitrous/api/internal/platform/texto"
)

const codigoCampoAcima = "campo_acima_do_seu"

// AcessoCampo é o modo de uma classe para um sujeito.
type AcessoCampo struct {
	Classe string `json:"classe" maxLength:"30"`
	Modo   string `json:"modo" enum:"ver,revelar,mascarar,ocultar"`
}

// AcessoCamposSujeito são os modos configurados de um sujeito (a empresa, um grupo ou uma pessoa).
type AcessoCamposSujeito struct {
	SujeitoTipo string            `json:"sujeito_tipo" enum:"empresa,grupo,usuario"`
	SujeitoID   uuid.UUID         `json:"sujeito_id" doc:"Na empresa, o id da própria empresa"`
	Nome        string            `json:"nome"`
	Modos       map[string]string `json:"modos" doc:"Modo do motor por módulo na empresa (só os que não são compat): os campos só são protegidos nos módulos «ativo»"`
	Campos      []AcessoCampo     `json:"campos" doc:"Só as classes configuradas neste sujeito; as demais herdam"`
}

// AcessoCamposInput troca os modos configurados de um sujeito pela lista (vazia = tudo herdado).
type AcessoCamposInput struct {
	SujeitoTipo string        `json:"sujeito_tipo" enum:"empresa,grupo,usuario"`
	SujeitoID   *uuid.UUID    `json:"sujeito_id,omitempty" required:"false" doc:"Obrigatório para grupo e pessoa; na empresa fica vazio"`
	Campos      []AcessoCampo `json:"campos" maxItems:"50"`
}

// AcessoMeusCampos são as restrições de campo em vigor para quem pergunta.
type AcessoMeusCampos struct {
	Campos []AcessoCampo `json:"campos" doc:"Só as classes com restrição; vazio = vê tudo o que as permissões permitem"`
}

func (s *Service) registrarCampos(api huma.API) {
	tag := []string{"Configurações"}
	admin := acesso.Declarar(nil, acaoAdministrarGrupo)
	huma.Register(api, huma.Operation{OperationID: "catalogo-campos-sensiveis", Method: http.MethodGet, Path: "/acesso/campos/catalogo", Summary: "Classes de campo sensível e os modos de cada uma", Tags: tag, Security: httpapi.Bearer, Metadata: admin},
		func(ctx context.Context, _ *httpapi.Empty) (*struct{ Body []acesso.InfoClasse }, error) {
			l, err := s.CatalogoCampos(ctx)
			return &struct{ Body []acesso.InfoClasse }{l}, httpapi.Err(ctx, err)
		})
	huma.Register(api, huma.Operation{OperationID: "listar-campos-sensiveis", Method: http.MethodGet, Path: "/acesso/campos", Summary: "Modos de campo sensível da empresa, de um grupo ou de uma pessoa", Tags: tag, Security: httpapi.Bearer, Metadata: admin},
		func(ctx context.Context, in *struct {
			SujeitoTipo string    `query:"sujeito_tipo" enum:"empresa,grupo,usuario"`
			SujeitoID   uuid.UUID `query:"sujeito_id" required:"false" format:"uuid" doc:"Obrigatório para grupo e pessoa; na empresa fica vazio"`
		}) (*struct{ Body AcessoCamposSujeito }, error) {
			l, err := s.ListarCampos(ctx, in.SujeitoTipo, opcionalID(in.SujeitoID))
			return &struct{ Body AcessoCamposSujeito }{l}, httpapi.Err(ctx, err)
		})
	huma.Register(api, huma.Operation{OperationID: "salvar-campos-sensiveis", Method: http.MethodPut, Path: "/acesso/campos", Summary: "Trocar os modos de campo sensível de um sujeito", Tags: tag, Security: httpapi.Bearer, Metadata: admin,
		Description: "Substitui a lista (vazia = tudo herdado). Valores em dinheiro, percentuais e horários só aceitam «ver» ou «ocultar». Ninguém altera os próprios campos (403 acesso_proprio) nem abre para outros o que não vê (403 campo_acima_do_seu); quem tem «*» fica de fora. Só valem nos módulos em modo ativo."},
		func(ctx context.Context, in *struct{ Body AcessoCamposInput }) (*struct{ Body AcessoCamposSujeito }, error) {
			l, err := s.SalvarCampos(ctx, in.Body)
			return &struct{ Body AcessoCamposSujeito }{l}, httpapi.Err(ctx, err)
		})
	huma.Register(api, huma.Operation{OperationID: "meus-campos-protegidos", Method: http.MethodGet, Path: "/eu/campos", Summary: "Campos sensíveis com restrição para quem pergunta", Tags: tag, Security: httpapi.Bearer, Metadata: acesso.Declarar(nil, "*")},
		func(ctx context.Context, _ *httpapi.Empty) (*struct{ Body AcessoMeusCampos }, error) {
			l, err := s.MeusCampos(ctx)
			return &struct{ Body AcessoMeusCampos }{l}, httpapi.Err(ctx, err)
		})
}

// CatalogoCampos devolve as classes (a tela monta o editor por aqui).
func (s *Service) CatalogoCampos(ctx context.Context) ([]acesso.InfoClasse, error) {
	if err := s.exigirAdministrarAcesso(ctx); err != nil {
		return nil, err
	}
	return acesso.CatalogoClasses(), nil
}

// MeusCampos devolve as restrições em vigor de quem pergunta. Não exige permissão: é só o que vale para si.
func (s *Service) MeusCampos(ctx context.Context) (AcessoMeusCampos, error) {
	out := AcessoMeusCampos{Campos: []AcessoCampo{}}
	for _, c := range acesso.CatalogoClasses() {
		if m := acesso.ModoCampo(ctx, c.Classe); m != acesso.CampoVer {
			out.Campos = append(out.Campos, AcessoCampo{Classe: c.Classe, Modo: m})
		}
	}
	return out, nil
}

// sujeitoCampos reaproveita a conferência de sujeito dos limites; loja não tem modo de campo.
func sujeitoCampos(ctx context.Context, tx pgx.Tx, tipo string, id *uuid.UUID) (uuid.UUID, string, error) {
	if tipo == acesso.SujeitoLoja {
		return uuid.Nil, "", apperr.Invalid(map[string]string{"sujeito_tipo": "Escolha empresa, grupo ou pessoa."})
	}
	sid, nome, _, err := sujeitoLimite(ctx, tx, tipo, id)
	return sid, nome, err
}

// ListarCampos lê os modos configurados de um sujeito.
func (s *Service) ListarCampos(ctx context.Context, tipo string, id *uuid.UUID) (AcessoCamposSujeito, error) {
	var out AcessoCamposSujeito
	if err := s.exigirAdministrarAcesso(ctx); err != nil {
		return out, err
	}
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		var err error
		out, err = s.lerCamposSujeito(ctx, tx, tipo, id)
		return err
	})
	return out, err
}

func (s *Service) lerCamposSujeito(ctx context.Context, tx pgx.Tx, tipo string, id *uuid.UUID) (AcessoCamposSujeito, error) {
	sid, nome, err := sujeitoCampos(ctx, tx, tipo, id)
	out := AcessoCamposSujeito{SujeitoTipo: tipo, SujeitoID: sid, Nome: nome, Modos: s.modosVisiveis(ctx), Campos: []AcessoCampo{}}
	if err != nil {
		return out, err
	}
	rows, err := tx.Query(ctx, `SELECT classe, modo FROM politica_campos WHERE sujeito_tipo = $1 AND sujeito_id = $2 ORDER BY classe`, tipo, sid)
	if err != nil {
		return out, err
	}
	l, err := pgx.CollectRows(rows, pgx.RowToStructByPos[AcessoCampo])
	if len(l) > 0 {
		out.Campos = l
	}
	return out, err
}

// SalvarCampos troca os modos configurados de um sujeito. Regras: exige config.grupos; ninguém altera os próprios (403 acesso_proprio) e
// quem altera os de uma pessoa precisa ter poder sobre ela; quem não tem «*» não abre, para ninguém, uma classe além do que vê (403
// campo_acima_do_seu) nem altera, num grupo seu ou na empresa, de modo a passar a ver mais.
func (s *Service) SalvarCampos(ctx context.Context, in AcessoCamposInput) (AcessoCamposSujeito, error) {
	var out AcessoCamposSujeito
	if err := s.exigirAdministrarAcesso(ctx); err != nil {
		return out, err
	}
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		sid, _, err := sujeitoCampos(ctx, tx, in.SujeitoTipo, in.SujeitoID)
		if err != nil {
			return err
		}
		if in.SujeitoTipo == acesso.SujeitoUsuario {
			if err := guardaAcessoPessoa(ctx, tx, sid); err != nil {
				return err
			}
		}
		f := apperr.Fields{}
		if !texto.CabeLista(f, "campos", len(in.Campos), 50, "A lista de campos") {
			return f.Err()
		}
		vistos := map[string]bool{}
		for i, c := range in.Campos {
			campo := fmt.Sprintf("campos[%d]", i)
			info, ok := acesso.InfoDaClasse(c.Classe)
			switch {
			case !ok:
				f.Add(campo+".classe", "Classe de campo desconhecida.")
			case vistos[c.Classe]:
				f.Add(campo+".classe", "Cada classe aparece uma vez só.")
			case !slices.Contains(info.Modos, c.Modo):
				f.Add(campo+".modo", "«"+info.Nome+"» não aceita este modo.")
			}
			vistos[c.Classe] = true
		}
		if err := f.Err(); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtext('politica_campos'), hashtext(app_tenant()::text))`); err != nil {
			return err
		}
		p := authctx.Atual(ctx)
		editor := p.DonoID()
		if perms.PodeConceder(ctx, []string{"*"}) {
			editor = uuid.Nil
		}
		meus := func() (map[string]string, error) {
			regras, _, err := acesso.LerRegrasCampo(ctx, tx, p.TenantID, editor, s.Now())
			return acesso.ResolverCampos(regras), err
		}
		grau := func(m map[string]string, classe string) int {
			if v, ok := m[classe]; ok {
				return acesso.GrauCampo(v)
			}
			return acesso.GrauCampo(acesso.CampoVer)
		}
		var antes map[string]string
		if editor != uuid.Nil {
			if antes, err = meus(); err != nil {
				return err
			}
			atual, err := s.lerCamposSujeito(ctx, tx, in.SujeitoTipo, in.SujeitoID)
			if err != nil {
				return err
			}
			velho, novo := map[string]string{}, map[string]string{}
			for _, c := range atual.Campos {
				velho[c.Classe] = c.Modo
			}
			for _, c := range in.Campos {
				novo[c.Classe] = c.Modo
			}
			for _, c := range acesso.CatalogoClasses() {
				if grau(novo, c.Classe) > grau(velho, c.Classe) && grau(novo, c.Classe) > grau(antes, c.Classe) {
					return apperr.ForbiddenCode(codigoCampoAcima, "Você não pode abrir «"+c.Nome+"» além do que você mesmo vê. Peça a quem vê.")
				}
			}
		}
		if _, err := tx.Exec(ctx, `DELETE FROM politica_campos WHERE sujeito_tipo = $1 AND sujeito_id = $2`, in.SujeitoTipo, sid); err != nil {
			return err
		}
		for _, c := range in.Campos {
			if _, err := tx.Exec(ctx, `INSERT INTO politica_campos (tenant_id, sujeito_tipo, sujeito_id, classe, modo, por_id)
				VALUES (app_tenant(), $1, $2, $3, $4, $5)`, in.SujeitoTipo, sid, c.Classe, c.Modo, num.UUIDOuNil(p.UserID)); err != nil {
				return err
			}
		}
		if editor != uuid.Nil {
			depois, err := meus()
			if err != nil {
				return err
			}
			for _, c := range acesso.CatalogoClasses() {
				if grau(depois, c.Classe) > grau(antes, c.Classe) {
					return apperr.ForbiddenCode(codigoAcessoProprio, "Esta alteração faria você ver mais de «"+c.Nome+"». "+msgAcessoProprio)
				}
			}
		}
		if err := audit.Log(ctx, tx, "politica_campos", sid, "campos_alterados", map[string]any{"sujeito_tipo": in.SujeitoTipo, "campos": in.Campos}); err != nil {
			return err
		}
		if in.SujeitoTipo == acesso.SujeitoUsuario {
			if err := alertarAcessoPessoa(ctx, tx, sid, "campos"); err != nil {
				return err
			}
		}
		out, err = s.lerCamposSujeito(ctx, tx, in.SujeitoTipo, in.SujeitoID)
		return err
	})
	return out, err
}

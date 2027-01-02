package marketing

import (
	"context"
	"fmt"
	"strings"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/audit"
	"nitrous/api/internal/platform/db"
	"nitrous/api/internal/platform/httpapi"
	"nitrous/api/internal/platform/perms"
	"nitrous/api/internal/platform/tags"
	"nitrous/api/internal/platform/texto"
)

const verPublico = "marketing.promocoes.ver|marketing.promocoes.editar"
const editarPublico = "marketing.promocoes.editar"

type CondicaoPublicoMarketing struct {
	Tipo   string     `json:"tipo" enum:"inativos,produto,grupo,tag_produto,aniversario,cidade,etiqueta,loja,lote" jsonschema:"Tipo da condição. Valores: inativos, produto, grupo, tag_produto, aniversario, cidade, etiqueta, loja, lote"`
	ID     *uuid.UUID `json:"id,omitempty" jsonschema:"id (uuid) do produto, grupo, etiqueta, loja ou lote, conforme o tipo"`
	Dias   int        `json:"dias,omitempty" jsonschema:"inativos: dias sem comprar"`
	Meses  int        `json:"meses,omitempty" jsonschema:"inativos: meses sem comprar (use dias ou meses)"`
	Mes    int        `json:"mes,omitempty" doc:"1 a 12, zero usa o mês atual"`
	Cidade string     `json:"cidade,omitempty" maxLength:"100" jsonschema:"cidade (tipo cidade; até 100 caracteres)"`
	UF     string     `json:"uf,omitempty" maxLength:"2" jsonschema:"sigla do estado com 2 letras (tipo cidade)"`
}

type CondicoesPublicoMarketing struct {
	Condicoes []CondicaoPublicoMarketing `json:"condicoes" maxItems:"20" jsonschema:"condições do público (lista, até 20)"`
	Combinar  string                     `json:"combinar" enum:"e,ou" jsonschema:"e: todas as condições; ou: qualquer uma"`
}

type SalvarPublicoMarketing struct {
	Nome string `json:"nome" minLength:"1" maxLength:"100" jsonschema:"nome do público salvo"`
	CondicoesPublicoMarketing
}

type PublicoSalvoMarketing struct {
	ID uuid.UUID `json:"id"`
	SalvarPublicoMarketing
}

type CandidatoPublicoMarketing struct {
	ID        uuid.UUID `json:"id"`
	Nome      string    `json:"nome"`
	Email     string    `json:"email" sensivel:"contato"`
	consentiu bool
	bloqueado bool
}

type ContagemPublicoMarketing struct {
	Atendem          int                                     `json:"atendem"`
	ComEmail         int                                     `json:"com_email"`
	ComConsentimento int                                     `json:"com_consentimento"`
	ForaDoBloqueio   int                                     `json:"fora_do_bloqueio"`
	Bloqueados       int                                     `json:"bloqueados"`
	Duplicados       int                                     `json:"duplicados"`
	Amostra          httpapi.Page[CandidatoPublicoMarketing] `json:"amostra"`
}

func validarCondicoes(in CondicoesPublicoMarketing) error {
	if (in.Combinar != "e" && in.Combinar != "ou") || len(in.Condicoes) > 20 {
		return apperr.Invalid(map[string]string{"condicoes": "Escolha E ou OU e use até 20 condições."})
	}
	for i, c := range in.Condicoes {
		var valida bool
		switch c.Tipo {
		case "inativos":
			valida = c.Dias >= 1 && c.Dias <= 3650
		case "produto", "grupo", "tag_produto":
			valida = c.ID != nil && *c.ID != uuid.Nil && c.Meses >= 1 && c.Meses <= 120
		case "aniversario":
			valida = c.Mes >= 0 && c.Mes <= 12
		case "cidade":
			uf := strings.ToUpper(strings.TrimSpace(c.UF))
			valida = (strings.TrimSpace(c.Cidade) != "" || uf != "") && utf8.RuneCountInString(c.Cidade) <= 100 &&
				(uf == "" || strings.Contains("|AC|AL|AP|AM|BA|CE|DF|ES|GO|MA|MT|MS|MG|PA|PB|PR|PE|PI|RJ|RN|RS|RO|RR|SC|SP|SE|TO|", "|"+uf+"|") && len(uf) == 2)
		case "etiqueta", "loja", "lote":
			valida = c.ID != nil && *c.ID != uuid.Nil
		}
		if !valida {
			return apperr.Invalid(map[string]string{fmt.Sprintf("condicoes.%d", i): "Complete os dados da condição."})
		}
	}
	return nil
}

func (s *Service) ContarPublico(ctx context.Context, in CondicoesPublicoMarketing, f httpapi.ListParams) (out ContagemPublicoMarketing, err error) {
	if err = perms.Require(ctx, verPublico); err != nil {
		return
	}
	if err = validarCondicoes(in); err != nil {
		return
	}
	j := paginaJanela(f)
	out.Amostra.Page, out.Amostra.PerPage = j.Page, j.Per
	err = s.db.Tx(ctx, func(tx pgx.Tx) error {
		if err := confereCondicoes(ctx, tx, in.Condicoes); err != nil {
			return err
		}
		return s.contarCandidatos(ctx, tx, in, &out)
	})
	return
}

func (s *Service) elegiveis(ctx context.Context, candidatos []CandidatoPublicoMarketing, out *ContagemPublicoMarketing) ([]CandidatoPublicoMarketing, error) {
	out.Atendem = len(candidatos)
	emails := make(map[string]struct{})
	for i := range candidatos {
		c := &candidatos[i]
		c.Email = texto.NormalizarEmail(c.Email)
		if !texto.EmailValido(c.Email) {
			continue
		}
		out.ComEmail++
		if !c.consentiu {
			continue
		}
		out.ComConsentimento++
		if !c.bloqueado {
			emails[c.Email] = struct{}{}
		}
	}
	lista := make([]string, 0, len(emails))
	for email := range emails {
		lista = append(lista, email)
	}
	suprimidos, err := s.supressao.SupressoesMarketing(ctx, lista)
	if err != nil {
		return nil, err
	}
	elegiveis := make([]CandidatoPublicoMarketing, 0, len(emails))
	for _, c := range candidatos {
		if !texto.EmailValido(c.Email) || !c.consentiu {
			continue
		}
		if c.bloqueado || suprimidos[c.Email] {
			out.Bloqueados++
			continue
		}
		if _, existe := emails[c.Email]; !existe {
			out.Duplicados++
			continue
		}
		delete(emails, c.Email)
		elegiveis = append(elegiveis, c)
	}
	out.ForaDoBloqueio = len(elegiveis)
	return elegiveis, nil
}

func (s *Service) SalvarPublico(ctx context.Context, in SalvarPublicoMarketing) (out PublicoSalvoMarketing, err error) {
	if err = perms.Require(ctx, editarPublico); err != nil {
		return
	}
	in.Nome = strings.TrimSpace(in.Nome)
	if in.Nome == "" || utf8.RuneCountInString(in.Nome) > 100 {
		return out, apperr.Invalid(map[string]string{"nome": "Informe um nome de até 100 caracteres."})
	}
	if err = validarCondicoes(in.CondicoesPublicoMarketing); err != nil {
		return
	}
	if in.Condicoes == nil {
		in.Condicoes = []CondicaoPublicoMarketing{}
	}
	out.SalvarPublicoMarketing = in
	err = s.db.Tx(ctx, func(tx pgx.Tx) error {
		if err := confereCondicoes(ctx, tx, in.Condicoes); err != nil {
			return err
		}
		if err := tx.QueryRow(ctx, `INSERT INTO mk_publicos (nome,condicoes,combinar) VALUES ($1,$2,$3) RETURNING id`, in.Nome, in.Condicoes, in.Combinar).Scan(&out.ID); err != nil {
			return err
		}
		return audit.Log(ctx, tx, "mk_publico", out.ID, "criado", nil)
	})
	return
}

func (s *Service) Publicos(ctx context.Context, f httpapi.ListParams) (out httpapi.Page[PublicoSalvoMarketing], err error) {
	if err = perms.Require(ctx, verPublico); err != nil {
		return
	}
	jan := paginaJanela(f)
	out.Page, out.PerPage = jan.Page, jan.Per
	const base = ` FROM mk_publicos WHERE ($1='' OR strpos(lower(nome),lower($1))>0)`
	ordem := " " + db.DirecaoDe(f.Order)
	err = s.db.Tx(ctx, func(tx pgx.Tx) error {
		if err := tx.QueryRow(ctx, "SELECT count(*)"+base, f.Q).Scan(&out.Total); err != nil {
			return err
		}
		limite, argsJ := jan.SQLParam(2)
		rows, err := tx.Query(ctx, "SELECT id,nome,condicoes,combinar"+base+" ORDER BY lower(nome)"+ordem+",id"+limite,
			append([]any{f.Q}, argsJ...)...)
		if err != nil {
			return err
		}
		out.Items, err = pgx.CollectRows(rows, func(row pgx.CollectableRow) (p PublicoSalvoMarketing, err error) {
			err = row.Scan(&p.ID, &p.Nome, &p.Condicoes, &p.Combinar)
			return
		})
		return err
	})
	return
}

func confereCondicoes(ctx context.Context, tx pgx.Tx, condicoes []CondicaoPublicoMarketing) error {
	for _, c := range condicoes {
		tabela := map[string]string{"produto": "itens", "grupo": "grupos_produtos", "tag_produto": tags.Item.Etiquetas, "etiqueta": tags.Cliente.Etiquetas, "loja": "lojas", "lote": "item_lotes"}[c.Tipo]
		if tabela == "" {
			continue
		}
		var existe bool
		filtro := "id=$1"
		if c.Tipo == "produto" {
			filtro += " AND tipo='produto' AND deleted_at IS NULL"
		}
		if err := tx.QueryRow(ctx, "SELECT EXISTS(SELECT FROM "+tabela+" WHERE "+filtro+")", *c.ID).Scan(&existe); err != nil {
			return err
		}
		if !existe {
			return apperr.NotFound("Referência da condição")
		}
		if c.Tipo == "loja" {
			if err := perms.RequireLoja(ctx, tx, *c.ID); err != nil {
				return err
			}
		}
	}
	return nil
}

package marketing

import (
	"context"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/audit"
	"nitrous/api/internal/platform/authctx"
	"nitrous/api/internal/platform/db"
	"nitrous/api/internal/platform/httpapi"
	"nitrous/api/internal/platform/idempotencia"
	"nitrous/api/internal/platform/perms"
	"nitrous/api/internal/platform/rede"
	"nitrous/api/internal/platform/texto"
)

const enviarPromocao = "marketing.promocoes.enviar"

type BlocoCampanhaMarketing struct {
	Tipo              string                                   `json:"tipo" enum:"logo,titulo,texto,imagem,produtos,botao,divisor,espaco" jsonschema:"Tipo do bloco. Valores: logo, titulo, texto, imagem, produtos, botao, divisor, espaco"`
	Texto             string                                   `json:"texto,omitempty" maxLength:"10000" jsonschema:"texto do bloco (até 10000 caracteres); em botão, o rótulo"`
	URL               string                                   `json:"url,omitempty" maxLength:"2048" jsonschema:"endereço (link) do bloco: destino do botão ou da imagem (até 2048 caracteres)"`
	Alt               string                                   `json:"alt,omitempty" maxLength:"250" jsonschema:"texto alternativo da imagem (até 250 caracteres)"`
	Produtos          []uuid.UUID                              `json:"produtos,omitempty" maxItems:"30" jsonschema:"ids dos produtos do bloco de produtos (até 30)"`
	Colunas           int                                      `json:"colunas,omitempty" minimum:"1" maximum:"2" jsonschema:"colunas do bloco de produtos: 1 ou 2"`
	ExibirDePor       bool                                     `json:"exibir_de_por,omitempty" jsonschema:"true mostra o preço antigo riscado ao lado do novo"`
	OcultarSemEstoque bool                                     `json:"ocultar_sem_estoque,omitempty" jsonschema:"true esconde do bloco o produto sem estoque"`
	CongelarPreco     bool                                     `json:"congelar_preco,omitempty" jsonschema:"true salva os preços em precos_congelados e usa apenas eles no envio"`
	PrecosCongelados  map[string]PrecoProdutoCampanhaMarketing `json:"precos_congelados,omitempty" jsonschema:"preços fixados, por id do produto"`
}

type SalvarCampanhaMarketing struct {
	Nome          string     `json:"nome" minLength:"1" maxLength:"100" jsonschema:"nome da campanha (até 100 caracteres)"`
	Assunto       string     `json:"assunto,omitempty" maxLength:"200" jsonschema:"assunto do e-mail (até 200 caracteres)"`
	PreCabecalho  string     `json:"pre_cabecalho,omitempty" maxLength:"250" jsonschema:"texto de pré-cabeçalho do e-mail (até 250 caracteres)"`
	RemetenteNome string     `json:"remetente_nome,omitempty" maxLength:"100" jsonschema:"nome do remetente (até 100 caracteres)"`
	ResponderPara string     `json:"responder_para,omitempty" maxLength:"320" jsonschema:"e-mail para as respostas (até 320 caracteres)"`
	LojaID        *uuid.UUID `json:"loja_id,omitempty" jsonschema:"id (uuid) da loja da campanha; vazio: a loja atual"`
	CondicoesPublicoMarketing
	Blocos []BlocoCampanhaMarketing `json:"blocos" maxItems:"40" jsonschema:"blocos do conteúdo do e-mail, na ordem (até 40)"`
	Versao int                      `json:"versao,omitempty" jsonschema:"versão lida no GET da campanha; reenviada para não sobrescrever alterações de outro usuário"`
}

type CampanhaMarketing struct {
	ID uuid.UUID `json:"id"`
	SalvarCampanhaMarketing
	Situacao     string                `json:"situacao"`
	Totais       TotaisEnviosMarketing `json:"totais"`
	AgendadaPara *time.Time            `json:"agendada_para,omitempty"`
	IniciadaEm   *time.Time            `json:"iniciada_em,omitempty"`
	ConcluidaEm  *time.Time            `json:"concluida_em,omitempty"`
	PausaMotivo  string                `json:"pausa_motivo,omitempty"`
	CriadoEm     time.Time             `json:"criado_em"`
}

func validarCampanha(in *SalvarCampanhaMarketing) error {
	in.Nome = strings.TrimSpace(in.Nome)
	for _, campo := range []struct {
		nome, valor string
		max         int
	}{
		{"nome", in.Nome, 100}, {"assunto", in.Assunto, 200}, {"pre_cabecalho", in.PreCabecalho, 250}, {"remetente_nome", in.RemetenteNome, 100},
	} {
		if utf8.RuneCountInString(campo.valor) > campo.max || strings.ContainsAny(campo.valor, "\r\n") || (campo.nome == "nome" && campo.valor == "") {
			return apperr.Invalid(map[string]string{campo.nome: "Preencha o campo sem quebras de linha e respeite o limite de caracteres."})
		}
	}
	in.ResponderPara = strings.TrimSpace(in.ResponderPara)
	if in.ResponderPara != "" && !texto.EmailValido(in.ResponderPara) {
		return apperr.Invalid(map[string]string{"responder_para": "Informe um e-mail válido."})
	}
	if err := validarCondicoes(in.CondicoesPublicoMarketing); err != nil {
		return err
	}
	if in.Condicoes == nil {
		in.Condicoes = []CondicaoPublicoMarketing{}
	}
	if in.Blocos == nil {
		in.Blocos = []BlocoCampanhaMarketing{}
	}
	if len(in.Blocos) > 40 {
		return apperr.Invalid(map[string]string{"blocos": "Use até 40 blocos."})
	}
	for _, b := range in.Blocos {
		switch b.Tipo {
		case "logo", "titulo", "texto", "imagem", "produtos", "botao", "divisor", "espaco":
		default:
			return apperr.Invalid(map[string]string{"blocos": "Tipo de bloco inválido."})
		}
		if utf8.RuneCountInString(b.Texto) > 10000 || len(b.URL) > 2048 || utf8.RuneCountInString(b.Alt) > 250 || len(b.Produtos) > 30 || b.Colunas < 0 || b.Colunas > 2 {
			return apperr.Invalid(map[string]string{"blocos": "Um bloco ultrapassou o limite de conteúdo."})
		}
		if b.URL != "" {
			if _, motivo := rede.ValidarURL(b.URL, rede.Regras{ExigeHost: true, SemUsuario: true}); motivo != rede.URLOk {
				return apperr.Invalid(map[string]string{"blocos": "Use um endereço HTTP ou HTTPS válido."})
			}
		}
	}
	return nil
}

func (s *Service) SalvarCampanha(ctx context.Context, id uuid.UUID, in SalvarCampanhaMarketing) (out CampanhaMarketing, err error) {
	if err = perms.Require(ctx, editarPublico); err != nil {
		return
	}
	if err = validarCampanha(&in); err != nil {
		return
	}
	p := authctx.Atual(ctx)
	if in.LojaID == nil && p.LojaID != uuid.Nil {
		in.LojaID = &p.LojaID
	}
	var autor *uuid.UUID
	if p.UserID != uuid.Nil {
		autor = &p.UserID
	}
	// GRAVA-77: a chave só chega no cadastro do rascunho (a rota de edição não a aceita)
	err = idempotencia.Tx(ctx, s.db, &out, func(tx pgx.Tx) error {
		if err := confereCondicoes(ctx, tx, in.Condicoes); err != nil {
			return err
		}
		if in.LojaID != nil {
			var existe bool
			if err := tx.QueryRow(ctx, "SELECT EXISTS(SELECT FROM lojas WHERE id=$1)", *in.LojaID).Scan(&existe); err != nil {
				return err
			}
			if !existe {
				return apperr.NotFound("Loja")
			}
			if err := perms.RequireLoja(ctx, tx, *in.LojaID); err != nil {
				return err
			}
		}
		for _, b := range in.Blocos {
			for _, produto := range b.Produtos {
				if err := confereCondicoes(ctx, tx, []CondicaoPublicoMarketing{{Tipo: "produto", ID: &produto}}); err != nil {
					return err
				}
			}
		}
		var atual CampanhaMarketing
		if id != uuid.Nil {
			var err error
			atual, err = campanhaPorID(ctx, tx, id)
			if err != nil {
				return err
			}
			if atual.LojaID != nil {
				if err := perms.RequireLoja(ctx, tx, *atual.LojaID); err != nil {
					return err
				}
			}
		}
		if err := snapshotPrecos(ctx, tx, in.LojaID, in.Blocos, atual.Blocos); err != nil {
			return err
		}
		args := []any{in.Nome, in.Assunto, in.PreCabecalho, in.RemetenteNome, in.ResponderPara, in.LojaID, in.Condicoes, in.Combinar, in.Blocos}
		if id == uuid.Nil {
			out, err = lerCampanha(tx.QueryRow(ctx, `INSERT INTO mk_campanhas
				(nome,assunto,pre_cabecalho,remetente_nome,responder_para,loja_id,condicoes,combinar,blocos,criado_por)
				VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10) RETURNING `+colunasCampanha, append(args, autor)...))
			if err != nil {
				return err
			}
			return audit.Log(ctx, tx, "mk_campanha", out.ID, "criada", nil)
		}
		args = append(args, id, in.Versao)
		out, err = lerCampanha(tx.QueryRow(ctx, `UPDATE mk_campanhas SET nome=$1,assunto=$2,pre_cabecalho=$3,remetente_nome=$4,
			responder_para=$5,loja_id=$6,condicoes=$7,combinar=$8,blocos=$9,situacao='rascunho',agendada_para=NULL,versao=versao+1
			WHERE id=$10 AND versao=$11 AND situacao IN ('rascunho','agendada') RETURNING `+colunasCampanha, args...))
		if e, ok := apperr.As(err); ok && e.Kind == apperr.KindNotFound {
			return apperr.Conflict("A promoção foi alterada ou a edição foi encerrada. Atualize a página.")
		}
		if err != nil {
			return err
		}
		return audit.Log(ctx, tx, "mk_campanha", out.ID, "alterada", nil)
	})
	return
}

func (s *Service) Campanha(ctx context.Context, id uuid.UUID) (out CampanhaMarketing, err error) {
	if err = perms.Require(ctx, verPublico+"|"+enviarPromocao); err != nil {
		return
	}
	err = s.db.Tx(ctx, func(tx pgx.Tx) error {
		out, err = campanhaPorID(ctx, tx, id)
		if err == nil && out.LojaID != nil {
			return perms.RequireLoja(ctx, tx, *out.LojaID)
		}
		return err
	})
	return
}

func (s *Service) ExcluirCampanha(ctx context.Context, id uuid.UUID) error {
	if err := perms.Require(perms.SemPlano(ctx), editarPublico); err != nil {
		return err
	}
	return s.db.Tx(ctx, func(tx pgx.Tx) error {
		c, err := campanhaPorID(ctx, tx, id)
		if err != nil {
			return err
		}
		if c.LojaID != nil {
			if err := perms.RequireLoja(ctx, tx, *c.LojaID); err != nil {
				return err
			}
		}
		var modelo bool
		if err := tx.QueryRow(ctx, `SELECT EXISTS(SELECT FROM mk_jornadas WHERE campanha_modelo_id=$1)`, id).Scan(&modelo); err != nil {
			return err
		}
		if modelo {
			return apperr.Conflict("Esta promoção é o modelo de uma jornada. Altere o modelo da jornada antes de excluir.")
		}
		tag, err := tx.Exec(ctx, `DELETE FROM mk_campanhas WHERE id=$1 AND situacao='rascunho' AND versao=$2`, id, c.Versao)
		if err == nil && tag.RowsAffected() == 0 {
			return apperr.Conflict("Só é possível excluir um rascunho que não foi alterado.")
		}
		if err != nil {
			return err
		}
		return audit.Log(ctx, tx, "mk_campanha", id, "excluida", nil)
	})
}

type FiltrosCampanhaMarketing struct {
	httpapi.ListParams
	Situacao string `query:"situacao" enum:"rascunho,agendada,enviando,pausada,enviada,cancelada"`
	Desde    string `query:"desde" format:"date-time"`
	Ate      string `query:"ate" format:"date-time"`
}

func (s *Service) Campanhas(ctx context.Context, f FiltrosCampanhaMarketing) (out httpapi.Page[CampanhaMarketing], err error) {
	if err = perms.Require(ctx, verPublico+"|"+enviarPromocao); err != nil {
		return
	}
	var desde, ate *time.Time
	for _, filtro := range []struct {
		campo, valor string
		destino      **time.Time
	}{
		{"desde", f.Desde, &desde}, {"ate", f.Ate, &ate},
	} {
		if filtro.valor == "" {
			continue
		}
		data, e := time.Parse(time.RFC3339, filtro.valor)
		if e != nil {
			return out, apperr.Invalid(map[string]string{filtro.campo: "Informe a data e hora em RFC 3339."})
		}
		*filtro.destino = &data
	}
	jan := paginaJanela(f.ListParams)
	out.Page, out.PerPage = jan.Page, jan.Per
	err = s.db.Tx(ctx, func(tx pgx.Tx) error {
		lojas, restrito, err := perms.Restrito(ctx, tx)
		if err != nil {
			return err
		}
		const filtro = ` FROM mk_campanhas WHERE jornada_id IS NULL AND (NOT $1 OR loja_id=ANY($2)) AND
			($3='' OR situacao=$3) AND ($4='' OR strpos(lower(nome||' '||assunto),lower($4))>0) AND
			($5::timestamptz IS NULL OR criado_em >= $5) AND ($6::timestamptz IS NULL OR criado_em < $6)`
		args := []any{restrito, lojas, f.Situacao, f.Q, desde, ate}
		if err := tx.QueryRow(ctx, "SELECT count(*)"+filtro, args...).Scan(&out.Total); err != nil {
			return err
		}
		ordem := " " + db.Direcao(f.Order != "asc")
		campo := "criado_em"
		if f.Sort == "nome" {
			campo = "lower(nome)"
		}
		limite, argsJ := jan.SQLParam(len(args) + 1)
		rows, err := tx.Query(ctx, "SELECT "+colunasCampanha+filtro+" ORDER BY "+campo+ordem+",id"+limite, append(args, argsJ...)...)
		if err != nil {
			return err
		}
		out.Items, err = pgx.CollectRows(rows, func(row pgx.CollectableRow) (CampanhaMarketing, error) { return lerCampanha(row) })
		if err != nil {
			return err
		}
		return totaisDasCampanhas(ctx, tx, out.Items)
	})
	return
}

func (s *Service) ContarPublicoCampanha(ctx context.Context, id uuid.UUID, f httpapi.ListParams) (ContagemPublicoMarketing, error) {
	c, err := s.Campanha(ctx, id)
	if err != nil {
		return ContagemPublicoMarketing{}, err
	}
	return s.ContarPublico(ctx, c.CondicoesPublicoMarketing, f)
}

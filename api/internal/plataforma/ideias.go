package plataforma

import (
	"context"
	"errors"
	"log/slog"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"nitrous/api/internal/melhoria"
	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/edicao"
	"nitrous/api/internal/platform/storage"
	"nitrous/api/internal/platform/texto"
)

// ---------- Quadro «Ideias e novas funções» (CD-25) ----------
//
// As colunas «Sugestões recebidas», «Em análise» e «Aprovadas» são escolhidas pelo dono. «Em construção» e «No ar» vêm das etiquetas
// da issue ligada à ideia e nunca são escolhidas à mão. Issue com a etiqueta «ideia» que não nasceu aqui entra no quadro uma vez só
// (issue_numero é único). Nomes de empresas não vão para o GitHub.

const (
	etiquetaIdeia = "ideia"
	maxTextoIdeia = 4000
	maxIdeias     = 500 // o quadro mostra as mais novas; acima disso a tela avisa
	maxQuemPediu  = texto.MaxOpcoes
	tamTituloAlvo = 80
	entidadeIdeia = "ideia"
)

var (
	errColunaDaIssue = apperr.Conflict("A coluna desta ideia segue as etiquetas da issue no GitHub e não pode ser alterada aqui.")
	errVersaoIdeia   = apperr.ConflictCode(edicao.CodigoVersaoDesatualizada, "Esta ideia foi alterada em outra janela. Feche esta janela e abra a ideia novamente para ver a versão atual.")
)

type IdeiaCartao struct {
	ID        uuid.UUID `json:"id"`
	Titulo    string    `json:"titulo"`
	Coluna    string    `json:"coluna" enum:"sugerida,em_analise,aprovada,em_construcao,no_ar,descartada"`
	Esforco   string    `json:"esforco" enum:"baixo,medio,alto," doc:"Vazio = não estimado"`
	Valor     string    `json:"valor" enum:"baixo,medio,alto," doc:"Vazio = não estimado"`
	Empresas  int       `json:"empresas" doc:"Quantas empresas pediram"`
	Origem    string    `json:"origem" enum:"console,github" doc:"github: a issue já existia e o título e o texto vêm dela"`
	Issue     int       `json:"issue,omitempty"`
	URL       string    `json:"url,omitempty"`
	TemImagem bool      `json:"tem_imagem"`
	TemAudio  bool      `json:"tem_audio"`
	Encerrada bool      `json:"issue_encerrada" doc:"A issue foi encerrada sem publicação"`
	Versao    int       `json:"versao"`
	CriadaEm  time.Time `json:"criada_em"`
}

type IdeiasQuadro struct {
	Configurado  bool          `json:"configurado" doc:"Falso: falta NITROUS_GITHUB_ISSUES_TOKEN no servidor"`
	Disponivel   bool          `json:"disponivel" doc:"Falso: o GitHub não respondeu; «Em construção» e «No ar» mostram a última leitura"`
	Repo         string        `json:"repo"`
	AtualizadoEm *time.Time    `json:"atualizado_em,omitempty" doc:"Última leitura do GitHub"`
	Truncada     bool          `json:"truncada" doc:"O quadro parou no limite de ideias"`
	Itens        []IdeiaCartao `json:"itens"`
}

type IdeiaEmpresa struct {
	ID   uuid.UUID `json:"id"`
	Nome string    `json:"nome"`
}

type IdeiaDetalhe struct {
	IdeiaCartao
	Texto                string                        `json:"texto"`
	Imagem               string                        `json:"imagem,omitempty" doc:"Nome do anexo, baixado em /plataforma/melhorias/anexos/{nome}"`
	Audio                string                        `json:"audio,omitempty"`
	QuemPediu            []IdeiaEmpresa                `json:"quem_pediu"`
	Respostas            []melhoria.MelhoriaComentario `json:"respostas" doc:"Comentários da issue ligada"`
	RespostasDisponiveis bool                          `json:"respostas_disponiveis" doc:"Falso: há issue, mas o GitHub não pôde ser lido"`
}

type IdeiaNova struct {
	Pedido       uuid.UUID `json:"pedido" doc:"Identifica este pedido: repetir com o mesmo valor devolve a mesma ideia"`
	Titulo       string    `json:"titulo" minLength:"3" maxLength:"120"`
	Texto        string    `json:"texto,omitempty" maxLength:"4000"`
	ImagemBase64 string    `json:"imagem_base64,omitempty" maxLength:"4400000" doc:"PNG, JPEG, WebP ou GIF, até 3 MB, sem prefixo data:"`
	AudioBase64  string    `json:"audio_base64,omitempty" maxLength:"4400000" doc:"MP3, M4A, OGG, WAV ou WebM, até 3 MB, sem prefixo data:"`
	Motivo       string    `json:"motivo" minLength:"10" maxLength:"300"`
}

type IdeiaEdicao struct {
	Versao   int         `json:"versao" minimum:"1"`
	Titulo   string      `json:"titulo" minLength:"3" maxLength:"120"`
	Texto    string      `json:"texto,omitempty" maxLength:"4000"`
	Esforco  string      `json:"esforco,omitempty" enum:"baixo,medio,alto,"`
	Valor    string      `json:"valor,omitempty" enum:"baixo,medio,alto,"`
	Empresas []uuid.UUID `json:"empresas" maxItems:"500" doc:"Empresas que pediram (a lista substitui a anterior)"`
	Motivo   string      `json:"motivo" minLength:"10" maxLength:"300"`
}

type IdeiaMovimento struct {
	Versao int    `json:"versao" minimum:"1"`
	Para   string `json:"para" enum:"sugerida,em_analise,aprovada,descartada"`
	Motivo string `json:"motivo" minLength:"10" maxLength:"300"`
}

// colunaDaIdeia é a única regra da coluna: as etiquetas da issue valem mais que o estado escolhido.
func colunaDaIdeia(estado, situacao string) string {
	switch situacao {
	case melhoria.StatusEmProducao:
		return "no_ar"
	case melhoria.StatusEmConstrucao:
		return "em_construcao"
	}
	return estado
}

type ideiaLinha struct {
	id                                    uuid.UUID
	titulo, texto, estado, esforco, valor string
	origem, situacao, imagem, audio       string
	issue, versao, empresas               int
	criadaEm                              time.Time
}

const colunasIdeia = `i.id, i.titulo, i.texto, i.estado, coalesce(i.esforco, ''), coalesce(i.valor, ''), i.origem, i.issue_situacao, i.imagem, i.audio,
	coalesce(i.issue_numero, 0), i.versao, (SELECT count(*) FROM plataforma_ideias_empresas e WHERE e.ideia_id = i.id), i.criado_em`

func lerIdeia(r pgx.Row) (l ideiaLinha, err error) {
	err = r.Scan(&l.id, &l.titulo, &l.texto, &l.estado, &l.esforco, &l.valor, &l.origem, &l.situacao, &l.imagem, &l.audio, &l.issue, &l.versao, &l.empresas, &l.criadaEm)
	return
}

// travarIdeia lê a ideia com a linha travada até o fim da transação.
func travarIdeia(ctx context.Context, tx pgx.Tx, id uuid.UUID) (ideiaLinha, error) {
	l, err := lerIdeia(tx.QueryRow(ctx, `SELECT `+colunasIdeia+` FROM plataforma_ideias i WHERE i.id = $1 FOR UPDATE OF i`, id))
	if errors.Is(err, pgx.ErrNoRows) {
		return l, apperr.NotFound("Ideia")
	}
	return l, err
}

func (s *Service) cartao(l ideiaLinha) IdeiaCartao {
	c := IdeiaCartao{ID: l.id, Titulo: l.titulo, Coluna: colunaDaIdeia(l.estado, l.situacao), Esforco: l.esforco, Valor: l.valor, Empresas: l.empresas,
		Origem: l.origem, Issue: l.issue, TemImagem: l.imagem != "", TemAudio: l.audio != "", Encerrada: l.situacao == melhoria.StatusFechada,
		Versao: l.versao, CriadaEm: l.criadaEm}
	if l.issue > 0 && s.gh.console.Repo() != "" {
		c.URL = "https://github.com/" + s.gh.console.Repo() + "/issues/" + strconv.Itoa(l.issue)
	}
	return c
}

// Ideias é o quadro. Lê o GitHub (cache de 60 s) e guarda a situação de cada issue ligada, para o quadro continuar certo quando o
// GitHub não responde.
func (s *Service) Ideias(ctx context.Context) (IdeiasQuadro, error) {
	d, err := s.Dono(ctx)
	if err != nil {
		return IdeiasQuadro{}, err
	}
	out := IdeiasQuadro{Repo: s.gh.console.Repo(), Itens: []IdeiaCartao{}, Configurado: s.gh.console.Configurado()}
	var lista []melhoria.IssueGH
	if out.Configurado {
		l, _, em, ok := s.gh.console.Instantaneo(ctx)
		out.Disponivel = ok
		if !em.IsZero() {
			lista, out.AtualizadoEm = l, &em
		}
	}
	err = s.db.SysTx(ctx, func(tx pgx.Tx) error {
		if err := s.sincronizarIdeias(ctx, tx, lista); err != nil {
			return err
		}
		rows, err := tx.Query(ctx, `SELECT `+colunasIdeia+` FROM plataforma_ideias i ORDER BY i.criado_em DESC, i.id DESC LIMIT $1`, maxIdeias+1)
		if err != nil {
			return err
		}
		linhas, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (ideiaLinha, error) { return lerIdeia(r) })
		if len(linhas) > maxIdeias {
			linhas, out.Truncada = linhas[:maxIdeias], true
		}
		for _, l := range linhas {
			out.Itens = append(out.Itens, s.cartao(l))
		}
		return err
	})
	if err != nil {
		return IdeiasQuadro{}, err
	}
	s.auditarLeitura(ctx, d, "ideias")
	return out, nil
}

// sincronizarIdeias importa as issues «ideia» que ainda não estão no quadro e atualiza a situação das ligadas.
func (s *Service) sincronizarIdeias(ctx context.Context, tx pgx.Tx, lista []melhoria.IssueGH) error {
	if len(lista) == 0 {
		return nil
	}
	// a ideia aprovada cuja issue ainda não foi confirmada leva a marca no texto: essa issue não entra como outra ideia
	rows, err := tx.Query(ctx, `SELECT id FROM plataforma_ideias WHERE issue_numero IS NULL`)
	if err != nil {
		return err
	}
	semIssue, err := pgx.CollectRows(rows, pgx.RowTo[uuid.UUID])
	if err != nil {
		return err
	}
	marcas := map[string]bool{}
	for _, id := range semIssue {
		marcas[marcaDaIssue(etiquetaIdeia, id.String())] = true
	}
	var nums []int32
	var situacoes, titulos, textos, estados []string
	var criadas []time.Time
	var importar []bool
	for _, i := range lista {
		sit := melhoria.StatusDe(i.Estado, i.Etiquetas)
		titulo := texto.Reticencias(texto.Espacos(i.Titulo), maxTituloIssue)
		if len([]rune(titulo)) < 3 {
			titulo = "Ideia nº " + strconv.Itoa(i.Numero)
		}
		estado := "sugerida"
		switch sit {
		case melhoria.StatusFechada:
			estado = "descartada"
		case melhoria.StatusEmConstrucao, melhoria.StatusEmProducao:
			estado = "aprovada"
		}
		marcada := slices.ContainsFunc(strings.Split(i.Corpo, "\n"), func(l string) bool { return marcas[strings.TrimRight(l, "\r")] })
		nums = append(nums, int32(i.Numero))
		situacoes, titulos, estados = append(situacoes, sit), append(titulos, titulo), append(estados, estado)
		textos = append(textos, texto.Reticencias(i.Corpo, maxTextoIdeia))
		criadas = append(criadas, i.CriadaEm)
		importar = append(importar, melhoria.TemEtiqueta(i.Etiquetas, etiquetaIdeia) && !marcada)
	}
	ids := make([]uuid.UUID, len(nums))
	for k := range ids {
		ids[k] = uuid.Must(uuid.NewV7())
	}
	if _, err := tx.Exec(ctx, `INSERT INTO plataforma_ideias (id, titulo, texto, estado, origem, issue_numero, issue_situacao, criado_em, atualizado_em)
		SELECT v.id, v.titulo, v.texto, v.estado, 'github', v.numero, v.situacao, v.criada, $9
		FROM unnest($1::uuid[], $2::text[], $3::text[], $4::text[], $5::int[], $6::text[], $7::timestamptz[], $8::bool[])
			AS v(id, titulo, texto, estado, numero, situacao, criada, importar)
		WHERE v.importar
		ON CONFLICT (issue_numero) DO NOTHING`, ids, titulos, textos, estados, nums, situacoes, criadas, importar, s.Now()); err != nil {
		return err
	}
	_, err = tx.Exec(ctx, `UPDATE plataforma_ideias i SET issue_situacao = v.situacao,
			titulo = CASE WHEN i.origem = 'github' THEN v.titulo ELSE i.titulo END,
			texto = CASE WHEN i.origem = 'github' THEN v.texto ELSE i.texto END
		FROM unnest($1::int[], $2::text[], $3::text[], $4::text[]) AS v(numero, situacao, titulo, texto)
		WHERE i.issue_numero = v.numero AND (i.issue_situacao <> v.situacao OR (i.origem = 'github' AND (i.titulo <> v.titulo OR i.texto <> v.texto)))`,
		nums, situacoes, titulos, textos)
	return err
}

func empresasDaIdeia(ctx context.Context, tx pgx.Tx, id uuid.UUID) ([]IdeiaEmpresa, error) {
	rows, err := tx.Query(ctx, `SELECT t.id, t.nome FROM plataforma_ideias_empresas e JOIN app_console_tenants() t ON t.id = e.empresa_id
		WHERE e.ideia_id = $1 ORDER BY t.nome, t.id`, id)
	if err != nil {
		return nil, err
	}
	out, err := pgx.CollectRows(rows, pgx.RowToStructByPos[IdeiaEmpresa])
	if out == nil {
		out = []IdeiaEmpresa{}
	}
	return out, err
}

// Ideia é o detalhe, com a resposta do orquestrador: os comentários da issue ligada.
func (s *Service) Ideia(ctx context.Context, id uuid.UUID) (IdeiaDetalhe, error) {
	if _, err := s.Dono(ctx); err != nil {
		return IdeiaDetalhe{}, err
	}
	var out IdeiaDetalhe
	err := s.db.SysTx(ctx, func(tx pgx.Tx) error {
		l, err := lerIdeia(tx.QueryRow(ctx, `SELECT `+colunasIdeia+` FROM plataforma_ideias i WHERE i.id = $1`, id))
		if errors.Is(err, pgx.ErrNoRows) {
			return apperr.NotFound("Ideia")
		}
		if err != nil {
			return err
		}
		out = IdeiaDetalhe{IdeiaCartao: s.cartao(l), Texto: l.texto, Imagem: l.imagem, Audio: l.audio,
			Respostas: []melhoria.MelhoriaComentario{}, RespostasDisponiveis: true}
		out.QuemPediu, err = empresasDaIdeia(ctx, tx, id)
		return err
	})
	if err != nil {
		return IdeiaDetalhe{}, err
	}
	if out.Issue > 0 {
		out.RespostasDisponiveis = false
		if s.gh.console.Configurado() {
			d, err := s.gh.console.Detalhe(ctx, out.Issue)
			if err != nil {
				slog.WarnContext(ctx, "console: comentários da ideia", "err", err)
				return out, nil
			}
			out.Respostas, out.RespostasDisponiveis = d.ListaComentarios, true
		}
	}
	return out, nil
}

// CriarIdeia registra a ideia com os anexos conferidos pelos bytes.
func (s *Service) CriarIdeia(ctx context.Context, in IdeiaNova) (IdeiaCartao, error) {
	d, err := s.Dono(ctx)
	if err != nil {
		return IdeiaCartao{}, err
	}
	f := apperr.Fields{}
	motivo := exigirMotivo(f, in.Motivo)
	titulo, corpo := texto.Espacos(in.Titulo), strings.TrimSpace(in.Texto)
	conferirTituloETexto(f, titulo, corpo)
	if in.Pedido == uuid.Nil {
		f.Add("pedido", "Identificação do pedido ausente.")
	}
	img, extImg := melhoria.LerImagem(f, "imagem_base64", in.ImagemBase64)
	aud, extAud := melhoria.LerAudio(f, "audio_base64", in.AudioBase64)
	if err := f.Err(); err != nil {
		return IdeiaCartao{}, err
	}
	var nomes [2]string
	var gravados []string
	descartar := func() {
		for _, n := range gravados {
			storage.Remover(context.WithoutCancel(ctx), s.arquivos, melhoria.ChaveAnexo(n), "ideias.anexo_sem_ideia")
		}
	}
	for k, a := range []struct {
		dados []byte
		ext   string
	}{{img, extImg}, {aud, extAud}} {
		if a.dados == nil {
			continue
		}
		if s.arquivos == nil {
			return IdeiaCartao{}, errors.New("armazenamento de arquivos não configurado")
		}
		nomes[k] = uuid.NewString() + "." + a.ext
		if err := s.arquivos.Put(ctx, melhoria.ChaveAnexo(nomes[k]), a.dados); err != nil {
			descartar()
			return IdeiaCartao{}, err
		}
		gravados = append(gravados, nomes[k])
	}
	var l ideiaLinha
	repetida := false
	err = s.db.SysTx(ctx, func(tx pgx.Tx) error {
		tag, err := tx.Exec(ctx, `INSERT INTO plataforma_ideias (id, titulo, texto, imagem, audio, criado_em, atualizado_em)
			VALUES ($1, $2, $3, $4, $5, $6, $6) ON CONFLICT (id) DO NOTHING`, in.Pedido, titulo, corpo, nomes[0], nomes[1], s.Now())
		if err != nil {
			return err
		}
		repetida = tag.RowsAffected() == 0
		if !repetida {
			if err := s.auditarIdeia(ctx, tx, d, "ideia.criar", titulo, motivo, map[string]any{"imagem": nomes[0] != "", "audio": nomes[1] != ""}); err != nil {
				return err
			}
		}
		l, err = travarIdeia(ctx, tx, in.Pedido)
		return err
	})
	if err != nil || repetida {
		descartar()
	}
	if err != nil {
		return IdeiaCartao{}, err
	}
	return s.cartao(l), nil
}

func conferirTituloETexto(f apperr.Fields, titulo, corpo string) {
	if len([]rune(titulo)) < 3 {
		f.Add("titulo", "Informe um título com pelo menos 3 caracteres.")
	}
	texto.Cabe(f, "titulo", titulo, maxTituloIssue, "O título")
	texto.Cabe(f, "texto", corpo, maxTextoIdeia, "O texto")
}

func (s *Service) auditarIdeia(ctx context.Context, tx pgx.Tx, d Dono, acao, titulo, motivo string, dados map[string]any) error {
	return s.auditarTx(ctx, tx, d, Acao{Nome: acao, AlvoTipo: entidadeIdeia, AlvoNome: texto.Reticencias(melhoria.Sanitizar(titulo), tamTituloAlvo), Motivo: motivo, Dados: dados})
}

// EditarIdeia grava título, texto, esforço, valor e quem pediu, com a versão que a pessoa leu.
func (s *Service) EditarIdeia(ctx context.Context, id uuid.UUID, in IdeiaEdicao) (IdeiaCartao, error) {
	d, err := s.Dono(ctx)
	if err != nil {
		return IdeiaCartao{}, err
	}
	f := apperr.Fields{}
	motivo := exigirMotivo(f, in.Motivo)
	titulo, corpo := texto.Espacos(in.Titulo), strings.TrimSpace(in.Texto)
	conferirTituloETexto(f, titulo, corpo)
	for campo, v := range map[string]string{"esforco": in.Esforco, "valor": in.Valor} {
		if v != "" && v != "baixo" && v != "medio" && v != "alto" {
			f.Add(campo, "Selecione baixo, médio ou alto.")
		}
	}
	texto.CabeLista(f, "empresas", len(in.Empresas), maxQuemPediu, "A lista de empresas")
	if err := f.Err(); err != nil {
		return IdeiaCartao{}, err
	}
	empresas := slices.Clone(in.Empresas)
	slices.SortFunc(empresas, func(a, b uuid.UUID) int { return strings.Compare(a.String(), b.String()) })
	empresas = slices.Compact(empresas)
	var l ideiaLinha
	err = s.db.SysTx(ctx, func(tx pgx.Tx) error {
		atual, err := travarIdeia(ctx, tx, id)
		if err != nil {
			return err
		}
		if atual.versao != in.Versao {
			return errVersaoIdeia
		}
		if atual.origem == "github" {
			titulo, corpo = atual.titulo, atual.texto // vêm da issue
		}
		var existem int
		if err := tx.QueryRow(ctx, `SELECT count(*) FROM app_console_tenants() WHERE id = ANY($1)`, empresas).Scan(&existem); err != nil {
			return err
		}
		if existem != len(empresas) {
			return apperr.Fields{"empresas": "Há empresa que não existe mais. Recarregue a lista."}.Err()
		}
		if _, err := tx.Exec(ctx, `UPDATE plataforma_ideias SET titulo = $2, texto = $3, esforco = NULLIF($4, ''), valor = NULLIF($5, ''),
			versao = versao + 1, atualizado_em = $6 WHERE id = $1`, id, titulo, corpo, in.Esforco, in.Valor, s.Now()); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `DELETE FROM plataforma_ideias_empresas WHERE ideia_id = $1`, id); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `INSERT INTO plataforma_ideias_empresas (ideia_id, empresa_id) SELECT $1, unnest($2::uuid[])`, id, empresas); err != nil {
			return err
		}
		if err := s.auditarIdeia(ctx, tx, d, "ideia.editar", titulo, motivo, map[string]any{"esforco": in.Esforco, "valor": in.Valor, "empresas": len(empresas)}); err != nil {
			return err
		}
		l, err = travarIdeia(ctx, tx, id)
		return err
	})
	if err != nil {
		return IdeiaCartao{}, err
	}
	return s.cartao(l), nil
}

// MoverIdeia troca a coluna. «Aprovada» abre a issue (uma só, mesmo repetindo) quando a ideia ainda não tem uma.
func (s *Service) MoverIdeia(ctx context.Context, id uuid.UUID, in IdeiaMovimento) (IdeiaCartao, error) {
	d, err := s.Dono(ctx)
	if err != nil {
		return IdeiaCartao{}, err
	}
	f := apperr.Fields{}
	motivo := exigirMotivo(f, in.Motivo)
	if !slices.Contains([]string{"sugerida", "em_analise", "aprovada", "descartada"}, in.Para) {
		f.Add("para", "Selecione a coluna.")
	}
	if err := f.Err(); err != nil {
		return IdeiaCartao{}, err
	}
	var l ideiaLinha
	var nomes []string
	abrir := false
	mudar := func(tx pgx.Tx, de string, issue int) error {
		acao := "ideia.mover"
		if in.Para == "aprovada" {
			acao = "ideia.aprovar"
		}
		dados := map[string]any{"de": de, "para": in.Para}
		if issue > 0 {
			dados["numero"] = issue
		}
		if err := s.auditarIdeia(ctx, tx, d, acao, l.titulo, motivo, dados); err != nil {
			return err
		}
		var err error
		l, err = travarIdeia(ctx, tx, id)
		return err
	}
	err = s.db.SysTx(ctx, func(tx pgx.Tx) error {
		var err error
		if l, err = travarIdeia(ctx, tx, id); err != nil {
			return err
		}
		if c := colunaDaIdeia(l.estado, l.situacao); c == "em_construcao" || c == "no_ar" {
			return errColunaDaIssue
		}
		// repetir o mesmo pedido não muda nada
		if l.estado == in.Para {
			return nil
		}
		if l.versao != in.Versao {
			return errVersaoIdeia
		}
		if in.Para == "aprovada" && l.issue == 0 {
			abrir = true
			empresas, err := empresasDaIdeia(ctx, tx, id)
			if err != nil {
				return err
			}
			for _, e := range empresas {
				nomes = append(nomes, e.Nome)
			}
			rows, err := tx.Query(ctx, `SELECT l.razao_social FROM app_console_lojas() l JOIN plataforma_ideias_empresas e ON e.empresa_id = l.tenant_id
				WHERE e.ideia_id = $1 AND l.razao_social IS NOT NULL`, id)
			if err != nil {
				return err
			}
			razoes, err := pgx.CollectRows(rows, pgx.RowTo[string])
			nomes = append(nomes, razoes...)
			return err
		}
		de := l.estado
		if _, err := tx.Exec(ctx, `UPDATE plataforma_ideias SET estado = $2, versao = versao + 1, atualizado_em = $3 WHERE id = $1`, id, in.Para, s.Now()); err != nil {
			return err
		}
		return mudar(tx, de, l.issue)
	})
	if err != nil {
		return IdeiaCartao{}, err
	}
	if !abrir {
		return s.cartao(l), nil
	}
	corpo := semNomes(l.texto, nomes)
	if corpo == "" {
		corpo = "(sem descrição)"
	}
	corpo += "\n\n---\nAprovada no quadro «Ideias e novas funções» do console do dono."
	if l.imagem != "" || l.audio != "" {
		corpo += " Os anexos ficam apenas no console."
	}
	de := l.estado
	_, err = s.abrirIssue(ctx, pedidoDeIssue{origem: etiquetaIdeia, chave: id.String(), titulo: semNomes(l.titulo, nomes), corpo: corpo, etiquetas: []string{etiquetaIdeia},
		aoSalvar: func(tx pgx.Tx, n int) error {
			// o quadro pode ter importado a mesma issue antes desta confirmação
			if _, err := tx.Exec(ctx, `DELETE FROM plataforma_ideias WHERE issue_numero = $2 AND origem = 'github' AND id <> $1`, id, n); err != nil {
				return err
			}
			if _, err := tx.Exec(ctx, `UPDATE plataforma_ideias SET estado = 'aprovada', issue_numero = $2, issue_situacao = $3, versao = versao + 1, atualizado_em = $4 WHERE id = $1`,
				id, n, melhoria.StatusNova, s.Now()); err != nil {
				return err
			}
			return mudar(tx, de, n)
		}})
	if err != nil {
		return IdeiaCartao{}, err
	}
	err = s.db.SysTx(ctx, func(tx pgx.Tx) (err error) { l, err = travarIdeia(ctx, tx, id); return })
	return s.cartao(l), err
}

// semNomes troca os nomes das empresas que pediram: eles nunca vão para o GitHub.
func semNomes(s string, nomes []string) string {
	// os mais longos primeiro: «Loja Serra Azul» antes de «Serra»
	slices.SortStableFunc(nomes, func(a, b string) int { return len(b) - len(a) })
	for _, n := range nomes {
		if n = strings.TrimSpace(n); len([]rune(n)) >= 3 {
			s = regexp.MustCompile(`(?i)`+regexp.QuoteMeta(n)).ReplaceAllString(s, "[empresa]")
		}
	}
	return s
}

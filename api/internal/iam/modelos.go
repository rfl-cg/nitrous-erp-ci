package iam

import (
	"context"
	"slices"
	"strings"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"nitrous/api/internal/platform/acesso"
	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/audit"
	"nitrous/api/internal/platform/perms"
	"nitrous/api/internal/platform/texto"
)

// Modelos de grupo, exportação e importação (PERM-23, docs/modulos/permissoes-v2.md §17). Os modelos do sistema moram em acesso/modelos.go;
// instanciar copia para a empresa sem vínculo vivo; o que o modelo ganha depois aparece como atualização, aceita item a item. Exportar e
// importar usam o formato «nitrous.politica/v1»: chaves do catálogo, sem id de pessoa. Importar confere cada chave (as desconhecidas são
// listadas, nunca ignoradas) e o poder de conceder de quem importa, tudo antes de gravar: ou entra tudo, ou nada muda.

// ModeloInstancia é um grupo da empresa que nasceu de um modelo, com o que o modelo ganhou desde então.
type ModeloInstancia struct {
	GrupoID         uuid.UUID `json:"grupo_id"`
	Nome            string    `json:"nome"`
	Versao          int       `json:"versao" doc:"Versão do modelo quando o grupo foi criado ou atualizado pela última vez"`
	Atualizavel     bool      `json:"atualizavel"`
	NovasPermissoes []string  `json:"novas_permissoes"`
	NovasNegadas    []string  `json:"novas_negadas"`
	Linhas          []string  `json:"linhas" doc:"O que o modelo ganhou, em frases: «o modelo Vendedor ganhou vendas.vendas.criar»"`
}

// ModeloGrupo é um modelo do catálogo do sistema e os grupos da empresa que vieram dele.
type ModeloGrupo struct {
	Chave      string            `json:"chave"`
	Versao     int               `json:"versao"`
	Nome       string            `json:"nome"`
	Descricao  string            `json:"descricao"`
	Tipo       string            `json:"tipo" enum:"papel,complemento,restricao"`
	Permissoes []string          `json:"permissoes"`
	Negadas    []string          `json:"negadas"`
	Instancias []ModeloInstancia `json:"instancias"`
}

// ModeloInstanciarInput leva o nome do grupo novo (vazio = o nome do modelo).
type ModeloInstanciarInput struct {
	Nome string `json:"nome,omitempty" required:"false" maxLength:"80"`
}

// ModeloAtualizarInput lista o que a empresa aceita da atualização do modelo (permissões e negações novas, pela chave).
type ModeloAtualizarInput struct {
	Aceitar []string `json:"aceitar" maxItems:"1000"`
}

// PoliticaExportadaGrupo é um grupo no arquivo de exportação.
type PoliticaExportadaGrupo struct {
	Nome            string   `json:"nome" minLength:"2" maxLength:"80"`
	Tipo            string   `json:"tipo" enum:"papel,complemento,restricao"`
	Descricao       *string  `json:"descricao,omitempty" required:"false" maxLength:"300"`
	Permissoes      []string `json:"permissoes" maxItems:"1000"`
	Negadas         []string `json:"negadas" maxItems:"1000"`
	ExigeDuasEtapas bool     `json:"exige_duas_etapas"`
	ModeloOrigem    *string  `json:"modelo_origem,omitempty" required:"false" maxLength:"60"`
	ModeloVersao    *int     `json:"modelo_versao,omitempty" required:"false"`
}

// PoliticaExportada é o arquivo de exportação (e a entrada da importação).
type PoliticaExportada struct {
	Formato string                   `json:"formato" maxLength:"40" doc:"Sempre nitrous.politica/v1"`
	Grupos  []PoliticaExportadaGrupo `json:"grupos" maxItems:"200"`
}

// PoliticaImportacaoInput é o pedido de importação; com previa=true nada é gravado.
type PoliticaImportacaoInput struct {
	Documento PoliticaExportada `json:"documento"`
	Previa    bool              `json:"previa" doc:"Apenas exibe o que seria incluído e o impacto, sem salvar"`
}

// PoliticaImportacao é o resultado (ou a prévia) da importação.
type PoliticaImportacao struct {
	Previa      bool                `json:"previa"`
	Criados     []string            `json:"criados"`
	Atualizados []string            `json:"atualizados"`
	Diff        []PoliticaGrupoDiff `json:"diff"`
	Impacto     PoliticaImpacto     `json:"impacto" doc:"Impacto nas pessoas dos grupos que já existem"`
}

type linhaOrigem struct {
	ID         uuid.UUID
	Nome       string
	Tipo       string
	Permissoes []string
	Negadas    []string
	Origem     *string
	Versao     *int
}

func lerOrigens(ctx context.Context, tx pgx.Tx) ([]linhaOrigem, error) {
	rows, err := tx.Query(ctx, `SELECT id, nome, tipo, permissoes, negadas, modelo_origem, modelo_versao FROM grupos_acesso ORDER BY nome, id`)
	if err != nil {
		return nil, err
	}
	l, err := pgx.CollectRows(rows, pgx.RowToStructByPos[linhaOrigem])
	for i := range l {
		l[i].Permissoes, l[i].Negadas = normLista(l[i].Permissoes), normLista(l[i].Negadas)
	}
	return l, err
}

func novasDoModelo(m acesso.Modelo, g linhaOrigem) (perms, negadas []string) {
	perms, negadas = []string{}, []string{}
	for _, k := range m.Permissoes {
		if !coberta(g.Permissoes, k) {
			perms = append(perms, k)
		}
	}
	for _, k := range m.Negadas {
		if !slices.Contains(g.Negadas, k) {
			negadas = append(negadas, k)
		}
	}
	return perms, negadas
}

// ListarModelos devolve o catálogo de modelos com os grupos da empresa que vieram de cada um e o que falta atualizar.
func (s *Service) ListarModelos(ctx context.Context) ([]ModeloGrupo, error) {
	if err := perms.Require(ctx, acaoAdministrarGrupo); err != nil {
		return nil, err
	}
	out := []ModeloGrupo{}
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		grupos, err := lerOrigens(ctx, tx)
		if err != nil {
			return err
		}
		for _, m := range acesso.Modelos() {
			mg := ModeloGrupo{Chave: m.Chave, Versao: m.Versao, Nome: m.Nome, Descricao: m.Descricao, Tipo: string(m.Tipo), Permissoes: normLista(m.Permissoes), Negadas: normLista(m.Negadas), Instancias: []ModeloInstancia{}}
			for _, g := range grupos {
				if g.Origem == nil || *g.Origem != m.Chave || g.Versao == nil {
					continue
				}
				i := ModeloInstancia{GrupoID: g.ID, Nome: g.Nome, Versao: *g.Versao, Linhas: []string{}}
				i.NovasPermissoes, i.NovasNegadas = []string{}, []string{}
				if *g.Versao < m.Versao {
					i.NovasPermissoes, i.NovasNegadas = novasDoModelo(m, g)
					i.Atualizavel = len(i.NovasPermissoes)+len(i.NovasNegadas) > 0
					for _, k := range i.NovasPermissoes {
						i.Linhas = append(i.Linhas, "o modelo "+m.Nome+" ganhou "+rotuloAcao(k))
					}
					for _, k := range i.NovasNegadas {
						i.Linhas = append(i.Linhas, "o modelo "+m.Nome+" passou a negar "+rotuloAcao(k))
					}
				}
				mg.Instancias = append(mg.Instancias, i)
			}
			out = append(out, mg)
		}
		return nil
	})
	return out, err
}

// InstanciarModelo copia o modelo para um grupo novo da empresa. Quem instancia só concede o que tem (mesma regra do POST /grupos-acesso).
func (s *Service) InstanciarModelo(ctx context.Context, chave string, in ModeloInstanciarInput) (Grupo, error) {
	m, ok := acesso.ModeloPorChave(chave)
	if !ok {
		return Grupo{}, apperr.NotFound("Modelo")
	}
	nome := strings.TrimSpace(in.Nome)
	if nome == "" {
		nome = m.Nome
	}
	gi := GrupoInput{Nome: nome, Permissoes: normLista(m.Permissoes), Negadas: normLista(m.Negadas), Tipo: string(m.Tipo), Descricao: &m.Descricao}
	negadas, err := validarGrupoInput(ctx, gi)
	if err != nil {
		return Grupo{}, err
	}
	var g Grupo
	err = s.db.Tx(ctx, func(tx pgx.Tx) error {
		g, err = s.salvarGrupoTx(ctx, tx, uuid.Nil, gi, negadas)
		if err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `UPDATE grupos_acesso SET modelo_origem = $2, modelo_versao = $3 WHERE id = $1`, g.ID, m.Chave, m.Versao); err != nil {
			return err
		}
		return audit.Log(ctx, tx, "grupo_acesso", g.ID, "modelo_instanciado", map[string]any{"modelo": m.Chave, "versao": m.Versao})
	})
	return g, err
}

// AtualizarGrupoDoModelo aplica ao grupo o que a empresa aceitou do modelo (só acrescenta; nada que o grupo já tem é tirado) e passa o grupo
// para a versão atual do modelo: o que ficou de fora é decisão da empresa e não volta a ser oferecido.
func (s *Service) AtualizarGrupoDoModelo(ctx context.Context, id uuid.UUID, in ModeloAtualizarInput) (Grupo, error) {
	if err := perms.Require(ctx, acaoAdministrarGrupo); err != nil {
		return Grupo{}, err
	}
	var g Grupo
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		grupos, err := lerOrigens(ctx, tx)
		if err != nil {
			return err
		}
		i := slices.IndexFunc(grupos, func(x linhaOrigem) bool { return x.ID == id })
		if i < 0 {
			return apperr.NotFound("Grupo de acesso")
		}
		atual := grupos[i]
		if atual.Origem == nil || atual.Versao == nil {
			return apperr.Conflict("Este grupo não foi criado a partir de um modelo.")
		}
		m, ok := acesso.ModeloPorChave(*atual.Origem)
		if !ok || *atual.Versao >= m.Versao {
			return apperr.Conflict("Este grupo já está na versão atual do modelo.")
		}
		novasP, novasN := novasDoModelo(m, atual)
		permissoes, negadas := slices.Clone(atual.Permissoes), slices.Clone(atual.Negadas)
		for _, k := range in.Aceitar {
			switch {
			case slices.Contains(novasP, k):
				permissoes = append(permissoes, k)
			case slices.Contains(novasN, k):
				negadas = append(negadas, k)
			default:
				return apperr.Invalid(map[string]string{"aceitar": "«" + k + "» não faz parte da atualização deste modelo."})
			}
		}
		gi := GrupoInput{Nome: atual.Nome, Permissoes: permissoes, Negadas: negadas, Tipo: atual.Tipo}
		negN, err := validarGrupoInput(ctx, gi)
		if err != nil {
			return err
		}
		if g, err = s.salvarGrupoTx(ctx, tx, id, gi, negN); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `UPDATE grupos_acesso SET modelo_versao = $2 WHERE id = $1`, id, m.Versao); err != nil {
			return err
		}
		return audit.Log(ctx, tx, "grupo_acesso", id, "modelo_atualizado", map[string]any{"modelo": m.Chave, "versao": m.Versao, "aceitas": len(in.Aceitar)})
	})
	return g, err
}

// ExportarPolitica gera o arquivo de exportação dos grupos pedidos (todos os que não são de sistema, se nenhum for pedido).
func (s *Service) ExportarPolitica(ctx context.Context, ids []uuid.UUID) (PoliticaExportada, error) {
	if err := perms.Require(ctx, acaoAdministrarGrupo); err != nil {
		return PoliticaExportada{}, err
	}
	f := apperr.Fields{}
	if !texto.CabeLista(f, "grupo_id", len(ids), texto.MaxGruposPolitica, "A seleção de grupos") {
		return PoliticaExportada{}, f.Err()
	}
	out := PoliticaExportada{Formato: acesso.FormatoPolitica, Grupos: []PoliticaExportadaGrupo{}}
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		grupos, err := lerGruposPolitica(ctx, tx)
		if err != nil {
			return err
		}
		origens, err := lerOrigens(ctx, tx)
		if err != nil {
			return err
		}
		por := map[uuid.UUID]linhaOrigem{}
		for _, o := range origens {
			por[o.ID] = o
		}
		pedidos := map[uuid.UUID]bool{}
		for _, id := range ids {
			pedidos[id] = true
		}
		for _, g := range grupos {
			if g.Sistema || (len(ids) > 0 && !pedidos[g.ID]) {
				continue
			}
			delete(pedidos, g.ID)
			e := PoliticaExportadaGrupo{Nome: g.Nome, Tipo: g.Tipo, Descricao: g.Descricao, Permissoes: g.Permissoes, Negadas: g.Negadas, ExigeDuasEtapas: g.ExigeDuasEtapas}
			if o := por[g.ID]; o.Origem != nil {
				e.ModeloOrigem, e.ModeloVersao = o.Origem, o.Versao
			}
			out.Grupos = append(out.Grupos, e)
		}
		if len(pedidos) > 0 {
			return apperr.NotFound("Grupo de acesso")
		}
		return nil
	})
	return out, err
}

// ImportarPolitica valida o arquivo contra o catálogo atual e contra o poder de quem importa, e então cria (ou atualiza, se o nome já existe)
// os grupos numa transação só. Chave desconhecida é erro listado, nunca ignorada; permissão acima do que quem importa tem recusa tudo.
func (s *Service) ImportarPolitica(ctx context.Context, in PoliticaImportacaoInput) (PoliticaImportacao, error) {
	out := PoliticaImportacao{Previa: in.Previa, Criados: []string{}, Atualizados: []string{}, Diff: []PoliticaGrupoDiff{}}
	if err := perms.Require(ctx, acaoAdministrarGrupo); err != nil {
		return out, err
	}
	doc := in.Documento
	f := apperr.Fields{}
	if !texto.CabeLista(f, "documento.grupos", len(doc.Grupos), texto.MaxGruposPolitica, "A lista de grupos do arquivo") {
		return out, f.Err()
	}
	if doc.Formato != acesso.FormatoPolitica {
		return out, apperr.Invalid(map[string]string{"documento.formato": "Formato desconhecido: use «" + acesso.FormatoPolitica + "»."})
	}
	var desconhecidas []string
	vistos := map[string]bool{}
	entradas := make([]GrupoInput, len(doc.Grupos))
	negadasN := make([][]string, len(doc.Grupos))
	for i, g := range doc.Grupos {
		nome := strings.TrimSpace(g.Nome)
		if vistos[strings.ToLower(nome)] {
			return out, apperr.Invalid(map[string]string{"documento.grupos": "O nome «" + nome + "» aparece duas vezes no arquivo."})
		}
		vistos[strings.ToLower(nome)] = true
		for _, k := range append(slices.Clone(g.Permissoes), g.Negadas...) {
			if !acesso.ChaveConhecida(k) && !slices.Contains(desconhecidas, k) {
				desconhecidas = append(desconhecidas, k)
			}
		}
		exige := g.ExigeDuasEtapas
		entradas[i] = GrupoInput{Nome: nome, Permissoes: normLista(g.Permissoes), Negadas: normLista(g.Negadas), Tipo: g.Tipo, Descricao: g.Descricao, ExigeDuasEtapas: &exige}
	}
	if len(desconhecidas) > 0 {
		return out, apperr.Invalid(map[string]string{"documento.grupos": "Chaves desconhecidas no arquivo: " + strings.Join(desconhecidas, ", ") + "."})
	}
	for i, gi := range entradas {
		n, err := validarGrupoInput(ctx, gi) // poder de conceder: quem importa não dá mais do que tem
		if err != nil {
			return out, err
		}
		negadasN[i] = n
	}
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		atuais, err := lerGruposPolitica(ctx, tx)
		if err != nil {
			return err
		}
		porNome := map[string]PoliticaGrupo{}
		for _, a := range atuais {
			porNome[strings.ToLower(a.Nome)] = a
		}
		var novos []PoliticaGrupo
		for i, gi := range entradas {
			a, existe := porNome[strings.ToLower(gi.Nome)]
			if existe && a.Sistema {
				return apperr.Conflict("O grupo Administração não pode ser alterado.")
			}
			depois := PoliticaGrupo{ID: a.ID, Nome: gi.Nome, Tipo: gi.Tipo, Permissoes: gi.Permissoes, Negadas: negadasN[i], Descricao: gi.Descricao, ExigeDuasEtapas: *gi.ExigeDuasEtapas}
			if existe {
				if d, mudou := diffGrupo(a, depois); mudou {
					out.Diff = append(out.Diff, d)
				}
				out.Atualizados = append(out.Atualizados, gi.Nome)
				novos = append(novos, depois)
			} else {
				out.Criados = append(out.Criados, gi.Nome)
			}
		}
		if out.Impacto, err = s.impactoDe(ctx, tx, novos); err != nil {
			return err
		}
		if in.Previa {
			return nil
		}
		for i, gi := range entradas {
			a, existe := porNome[strings.ToLower(gi.Nome)]
			id := uuid.Nil
			if existe {
				id = a.ID
			}
			g, err := s.salvarGrupoTx(ctx, tx, id, gi, negadasN[i])
			if err != nil {
				return err
			}
			if o := doc.Grupos[i].ModeloOrigem; !existe && o != nil && doc.Grupos[i].ModeloVersao != nil {
				if m, ok := acesso.ModeloPorChave(*o); ok && *doc.Grupos[i].ModeloVersao >= 1 && *doc.Grupos[i].ModeloVersao <= m.Versao {
					if _, err := tx.Exec(ctx, `UPDATE grupos_acesso SET modelo_origem = $2, modelo_versao = $3 WHERE id = $1`, g.ID, m.Chave, *doc.Grupos[i].ModeloVersao); err != nil {
						return err
					}
				}
			}
		}
		if err := s.exigirEmpresaDestrancada(ctx, tx); err != nil {
			return err
		}
		return audit.Log(ctx, tx, "politica", uuid.Must(uuid.NewV7()), "grupos_importados", map[string]any{"criados": len(out.Criados), "atualizados": len(out.Atualizados)})
	})
	return out, err
}

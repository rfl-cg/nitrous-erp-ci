package itens

import (
	"context"
	"fmt"
	"regexp"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"nitrous/api/internal/aprovacao"
	"nitrous/api/internal/cadastros"
	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/br"
	"nitrous/api/internal/platform/importacao"
	"nitrous/api/internal/platform/num"
	"nitrous/api/internal/platform/perms"
	"nitrous/api/internal/platform/planilha"
)

// ---------- Exportação ----------

func (s *Service) Exportar(ctx context.Context, tipo Tipo, f Filtro, formato string, ps aprovacao.PedidoSaida) ([]byte, string, error) {
	if err := perms.Require(ctx, tipo.perm("exportar")); err != nil {
		return nil, "", err
	}
	header, linhas, err := s.tabelaExportacao(ctx, tipo, f, 100)
	if err != nil {
		return nil, "", err
	}
	aba := map[Tipo]string{Produto: "Produtos", Servico: "Serviços"}[tipo]
	origem, err := aprovacao.NewService(s.db).ProtegerSaida(ctx, aprovacao.Saida{Modulo: "itens", Titulo: aba, Cabecalho: header, Linhas: linhas, Motivo: ps.Motivo, Pedir: ps.Pedir})
	if err != nil || ps.Pedir {
		return nil, "", err
	}
	nome := map[Tipo]string{Produto: "produtos", Servico: "servicos"}[tipo] + "-" + br.Hoje()
	if formato == "csv" {
		b, err := planilha.ToCSV(header, linhas)
		return b, nome + ".csv", err
	}
	b, err := planilha.XLSXComOrigem(aba, header, linhas, origem)
	return b, nome + ".xlsx", err
}

// ExportarCSVCompleto gera o CSV do cadastro inteiro (ativos e inativos), sem o teto de páginas da tela: é o que a exportação
// de todos os dados da empresa (EXP-01) usa, com as mesmas colunas e a mesma permissão de «Exportar».
func (s *Service) ExportarCSVCompleto(ctx context.Context, tipo Tipo) ([]byte, error) {
	if err := perms.Require(ctx, tipo.perm("exportar")); err != nil {
		return nil, err
	}
	header, linhas, err := s.tabelaExportacao(ctx, tipo, Filtro{}, 0)
	if err != nil {
		return nil, err
	}
	return planilha.ToCSV(header, linhas)
}

// tabelaExportacao devolve o cabeçalho e as linhas da exportação. maxPaginas limita as páginas de 500 lidas (0 = sem limite).
func (s *Service) tabelaExportacao(ctx context.Context, tipo Tipo, f Filtro, maxPaginas int) ([]string, [][]string, error) {
	tabelas, err := s.ListarTabelas(ctx)
	if err != nil {
		return nil, nil, err
	}
	verCustos := perms.PodeVerCustos(ctx)
	localizacao := false // «Localização de estoque»: só produtos, e só com a chave ligada
	if tipo == Produto {
		if err := s.db.Tx(ctx, func(tx pgx.Tx) (err error) {
			localizacao, err = cadastros.LocalizacaoLigada(ctx, tx)
			return err
		}); err != nil {
			return nil, nil, err
		}
	}
	header := []string{"Código", "Código de barras", "Nome", "Grupo", "Unidade"}
	if localizacao {
		header = append(header, "Localização")
	}
	if verCustos {
		header = append(header, "Valor de custo")
	}
	if tipo == Produto {
		for _, t := range tabelas {
			header = append(header, "Vr. "+t.Nome)
		}
		header = append(header, "Estoque")
	} else {
		header = append(header, "Valor de venda")
	}
	header = append(header, "Ativo", "Cadastrado em")
	var linhas [][]string
	f.PerPage, f.Page = 500, 1
	for {
		itens, total, err := s.Listar(ctx, tipo, f)
		if err != nil {
			return nil, nil, err
		}
		for _, it := range itens {
			l := []string{it.Codigo, it.CodigoBarras, it.Nome, it.GrupoNome, it.UnidadeSigla}
			if localizacao {
				l = append(l, it.Localizacao)
			}
			if verCustos {
				l = append(l, br.Moeda(it.CustoFinal))
			}
			if tipo == Produto {
				for _, t := range tabelas {
					l = append(l, br.Moeda(it.Precos[t.ID.String()]))
				}
				l = append(l, br.Virgula(it.Estoque))
			} else {
				l = append(l, br.Moeda(it.ValorVenda))
			}
			l = append(l, map[bool]string{true: "Sim", false: "Não"}[it.Ativo], br.DataBRDe(it.CriadoEm))
			linhas = append(linhas, l)
		}
		if f.Page*f.PerPage >= total || (maxPaginas > 0 && f.Page >= maxPaginas) {
			break
		}
		f.Page++
	}
	return header, linhas, nil
}

// ---------- Importação (mesmo assistente de Cadastros: enviar → ligar colunas → conferir → importar) ----------

var camposImport = []struct {
	cadastros.CampoImport
	sinonimos []string
	tipos     []Tipo
}{
	{cadastros.CampoImport{Chave: "nome", Nome: "Nome"}, []string{"nome", "produto", "descricao do produto", "servico"}, []Tipo{Produto, Servico}},
	{cadastros.CampoImport{Chave: "codigo", Nome: "Código interno"}, []string{"codigo", "codigo interno", "cod", "referencia"}, []Tipo{Produto, Servico}},
	{cadastros.CampoImport{Chave: "codigo_barras", Nome: "Código de barras"}, []string{"codigo de barras", "ean", "gtin", "barras"}, []Tipo{Produto}},
	{cadastros.CampoImport{Chave: "grupo", Nome: "Grupo"}, []string{"grupo", "categoria", "familia"}, []Tipo{Produto}},
	{cadastros.CampoImport{Chave: "unidade", Nome: "Unidade (sigla)"}, []string{"unidade", "un", "und"}, []Tipo{Produto}},
	{cadastros.CampoImport{Chave: "custo", Nome: "Valor de custo"}, []string{"custo", "valor de custo", "preco de custo"}, []Tipo{Produto, Servico}},
	{cadastros.CampoImport{Chave: "valor_venda", Nome: "Valor de venda"}, []string{"valor de venda", "preco", "preco de venda", "venda", "valor"}, []Tipo{Produto, Servico}},
	{cadastros.CampoImport{Chave: "estoque", Nome: "Estoque atual"}, []string{"estoque", "estoque atual", "saldo", "quantidade"}, []Tipo{Produto}},
	{cadastros.CampoImport{Chave: "estoque_minimo", Nome: "Estoque mínimo"}, []string{"estoque minimo", "minimo"}, []Tipo{Produto}},
	{cadastros.CampoImport{Chave: "ncm", Nome: "NCM"}, []string{"ncm"}, []Tipo{Produto}},
	{cadastros.CampoImport{Chave: "cest", Nome: "CEST"}, []string{"cest"}, []Tipo{Produto}},
	{cadastros.CampoImport{Chave: "origem", Nome: "Origem (0 a 8)"}, []string{"origem"}, []Tipo{Produto}},
	{cadastros.CampoImport{Chave: "peso_bruto", Nome: "Peso bruto (kg)"}, []string{"peso bruto", "peso"}, []Tipo{Produto}},
	{cadastros.CampoImport{Chave: "comissao", Nome: "Comissão (%)"}, []string{"comissao"}, []Tipo{Produto, Servico}},
	{cadastros.CampoImport{Chave: "descricao", Nome: "Descrição"}, []string{"descricao", "observacoes", "obs"}, []Tipo{Produto, Servico}},
}

func camposPara(tipo Tipo) []cadastros.CampoImport {
	out := []cadastros.CampoImport{}
	for _, c := range camposImport {
		for _, t := range c.tipos {
			if t == tipo {
				out = append(out, c.CampoImport)
			}
		}
	}
	return out
}

func sugerirMapeamento(tipo Tipo, colunas []string) map[string]string {
	campos := make([]cadastros.CampoComSinonimos, 0, len(camposImport))
	validos := map[string]bool{}
	for _, c := range camposImport {
		campos = append(campos, cadastros.CampoComSinonimos{Chave: c.Chave, Sinonimos: c.sinonimos})
	}
	for _, c := range camposPara(tipo) {
		validos[c.Chave] = true
	}
	return cadastros.SugerirMapeamento(colunas, campos, func(chave string) bool { return validos[chave] })
}

type PreviaItens struct {
	Total     int                `json:"total"`
	Validas   int                `json:"validas"`
	Invalidas int                `json:"invalidas"`
	Linhas    []LinhaPreviaItens `json:"linhas"`
}

type LinhaPreviaItens struct {
	Linha  int      `json:"linha"`
	Nome   string   `json:"nome"`
	Codigo string   `json:"codigo"`
	Grupo  string   `json:"grupo"`
	Valor  string   `json:"valor"`
	Valida bool     `json:"valida"`
	Erros  []string `json:"erros"`
}

func tipoDaImportacao(entidade string) (Tipo, bool) {
	switch entidade {
	case "produto":
		return Produto, true
	case "servico":
		return Servico, true
	}
	return "", false
}

func (s *Service) IniciarImportacao(ctx context.Context, tipo Tipo, arquivo string, data []byte) (cadastros.Importacao, error) {
	if err := perms.Require(ctx, tipo.perm("importar")); err != nil {
		return cadastros.Importacao{}, err
	}
	if err := cadastros.ConferirTamanhoImportacao(data); err != nil {
		return cadastros.Importacao{}, err
	}
	rows, err := cadastros.LerPlanilha(arquivo, data)
	if err != nil {
		return cadastros.Importacao{}, err
	}
	imp := cadastros.Importacao{ID: uuid.Must(uuid.NewV7()), Entidade: string(tipo), Arquivo: arquivo, Status: importacao.StatusMapeamento, Colunas: rows[0],
		Mapeamento: sugerirMapeamento(tipo, rows[0]), Campos: camposPara(tipo), Total: len(rows) - 1, Erros: []cadastros.LinhaErro{}, CriadoEm: time.Now()}
	imp.Amostra = rows[1:min(len(rows), 6)]
	err = s.db.Tx(ctx, func(tx pgx.Tx) error {
		return importacao.Repo{}.Criar(ctx, tx, importacao.Rascunho{ID: imp.ID, Entidade: imp.Entidade, Arquivo: arquivo, Colunas: imp.Colunas,
			Mapeamento: imp.Mapeamento, Linhas: rows[1:], Total: imp.Total})
	})
	return imp, err
}

func carregar(ctx context.Context, tx pgx.Tx, id uuid.UUID) (cadastros.Importacao, Tipo, [][]string, error) {
	var tipo Tipo
	reg, err := importacao.Repo{}.Ler(ctx, tx, id, func(entidade string) error {
		t, ok := tipoDaImportacao(entidade)
		if !ok {
			return apperr.NotFound("Importação")
		}
		tipo = t
		return perms.Require(ctx, t.perm("importar"))
	})
	if err != nil {
		return reg.Importacao, "", nil, err
	}
	imp := reg.Importacao
	imp.Campos = camposPara(tipo)
	imp.Amostra = reg.Linhas[:min(len(reg.Linhas), 5)]
	return imp, tipo, reg.Linhas, nil
}

type linhaItem struct {
	in    ItemInput
	grupo string // grupo novo a criar
}

// reOrigem é o código de 0 a 8 da NF-e, sozinho ou seguido da descrição («2 - Estrangeira»). «10», «80» e «1,5» não são um código.
var reOrigem = regexp.MustCompile(`^([0-8])(\s*[-–—:)].*|\s+\D.*)?$`)

// OrigemDaPlanilha lê a origem da mercadoria vinda de planilha ou de outro sistema (ROB-142): é a mesma leitura na importação de
// produtos e na migração, que recusam o que não for um código em vez de ficar com o primeiro dígito.
func OrigemDaPlanilha(s string) (int, bool) {
	m := reOrigem.FindStringSubmatch(strings.TrimSpace(s))
	if m == nil {
		return 0, false
	}
	return int(m[1][0] - '0'), true
}

func (c contextoItens) paraInput(tipo Tipo, colunas []string, mapa map[string]string, row []string) (linhaItem, []string) {
	v := map[string]string{}
	for i, col := range colunas {
		if campo, ok := mapa[col]; ok && campo != "" && i < len(row) {
			v[campo] = strings.TrimSpace(row[i])
		}
	}
	var erros []string
	in := ItemInput{Nome: v["nome"], Codigo: v["codigo"], CodigoBarras: v["codigo_barras"], Custo: num.DaPlanilha(v["custo"]), ComissaoPct: num.DaPlanilha(v["comissao"]),
		Descricao: v["descricao"], NCM: v["ncm"], CEST: v["cest"], PesoBruto: num.DaPlanilha(v["peso_bruto"])}
	l := linhaItem{}
	if o := v["origem"]; o != "" {
		n, ok := OrigemDaPlanilha(o)
		if !ok {
			erros = append(erros, "Origem deve ser um número de 0 a 8.")
		} else {
			in.Origem = &n
		}
	}
	if tipo == Servico {
		in.ValorVenda = num.DaPlanilha(v["valor_venda"])
	} else if vv := num.DaPlanilha(v["valor_venda"]); vv != "" && c.padrao != nil {
		in.Precos = []PrecoInput{{TabelaID: *c.padrao, Valor: &vv}}
	}
	if u := strings.ToUpper(v["unidade"]); u != "" {
		if id, ok := c.unidades[u]; ok {
			in.UnidadeID = &id
		} else {
			erros = append(erros, "Unidade "+u+" não cadastrada.")
		}
	} else if tipo == Produto {
		in.UnidadeID = c.unPadrao
	}
	if g := v["grupo"]; g != "" {
		if id, ok := c.grupos[br.Normalize(g)]; ok {
			in.GrupoID = &id
		} else {
			l.grupo = g
		}
	}
	for _, loja := range c.lojas {
		in.Lojas = append(in.Lojas, EstoqueLoja{LojaID: loja})
	}
	if len(in.Lojas) > 0 && tipo == Produto {
		in.Lojas[0].Atual = num.DaPlanilha(v["estoque"])
		in.Lojas[0].Minimo = num.DaPlanilha(v["estoque_minimo"])
	}
	l.in = in
	return l, erros
}

func (s *Service) conferir(ctx context.Context, tx pgx.Tx, tipo Tipo, imp cadastros.Importacao, rows [][]string) (PreviaItens, []*linhaItem, error) {
	p := PreviaItens{Total: len(rows), Linhas: []LinhaPreviaItens{}}
	c, err := carregarContextoItens(ctx, tx)
	if err != nil {
		return p, nil, err
	}
	out := make([]*linhaItem, len(rows))
	vistos := map[string]int{}
	for i, row := range rows {
		li, erros := c.paraInput(tipo, imp.Colunas, imp.Mapeamento, row)
		l := LinhaPreviaItens{Linha: i + 2, Nome: li.in.Nome, Codigo: li.in.Codigo, Grupo: li.grupo}
		if li.grupo != "" {
			l.Grupo = li.grupo + " (novo)"
		}
		if tipo == Servico {
			l.Valor = li.in.ValorVenda
		} else if len(li.in.Precos) > 0 {
			l.Valor = *li.in.Precos[0].Valor
		}
		in := li.in
		if _, err := s.validar(ctx, tx, tipo, &in, uuid.Nil); err != nil {
			erros = append(erros, cadastros.Mensagens(err)...)
		}
		for _, k := range []string{in.Codigo, in.CodigoBarras} {
			if k == "" {
				continue
			}
			if prev, dup := vistos[k]; dup {
				erros = append(erros, fmt.Sprintf("Código %s repetido na planilha (linha %d).", k, prev))
			}
			vistos[k] = i + 2
		}
		l.Erros = nonNil(erros)
		l.Valida = len(erros) == 0
		if l.Valida {
			p.Validas++
			out[i] = &li
		} else {
			p.Invalidas++
		}
		p.Linhas = append(p.Linhas, l)
	}
	return p, out, nil
}

func (s *Service) MapearImportacao(ctx context.Context, id uuid.UUID, mapa map[string]string) (PreviaItens, error) {
	var prev PreviaItens
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		imp, tipo, rows, err := carregar(ctx, tx, id)
		if err != nil {
			return err
		}
		if err := importacao.ExigirMapeamento(imp.Status); err != nil {
			return err
		}
		limpo, err := planilha.LimparMapeamento(mapa, planilha.RegrasMapeamento{
			Obrigatorios: []planilha.Obrigatorio{{Qualquer: []string{"nome"}, Rotulo: "Nome"}},
		})
		if err != nil {
			return err
		}
		imp.Mapeamento = limpo
		if err := (importacao.Repo{}).GravarMapeamento(ctx, tx, id, limpo); err != nil {
			return err
		}
		prev, _, err = s.conferir(ctx, tx, tipo, imp, rows)
		return err
	})
	return prev, err
}

func (s *Service) ConfirmarImportacao(ctx context.Context, id uuid.UUID) (cadastros.Importacao, error) {
	var out cadastros.Importacao
	var tipo Tipo
	var linhas []*linhaItem
	var prev PreviaItens
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		imp, t, rows, err := carregar(ctx, tx, id)
		if err != nil {
			return err
		}
		if err := importacao.ExigirMapeamento(imp.Status); err != nil {
			return err
		}
		tipo = t
		prev, linhas, err = s.conferir(ctx, tx, tipo, imp, rows)
		return err
	})
	if err != nil {
		return out, err
	}
	if err := perms.Require(ctx, tipo.perm("criar")); err != nil {
		return out, err
	}
	erros := []cadastros.LinhaErro{}
	ok := 0
	gruposCriados := map[string]uuid.UUID{}
	for i, l := range prev.Linhas {
		if !l.Valida {
			erros = append(erros, cadastros.LinhaErro{Linha: l.Linha, Nome: l.Nome, Erros: l.Erros})
			continue
		}
		li := linhas[i]
		if li.grupo != "" {
			gid, achou := gruposCriados[br.Normalize(li.grupo)]
			if !achou {
				g, err := s.SalvarGrupo(ctx, uuid.Nil, GrupoProdutoInput{Nome: li.grupo})
				if err != nil {
					erros = append(erros, cadastros.LinhaErro{Linha: l.Linha, Nome: l.Nome, Erros: cadastros.Mensagens(err)})
					continue
				}
				gid = g.ID
				gruposCriados[br.Normalize(li.grupo)] = gid
			}
			li.in.GrupoID = &gid
		}
		// cada linha é gravada em sua própria transação: uma linha com problema não derruba as outras
		if _, err := s.salvar(comOrigem(ctx, OrigemImportacao), tipo, uuid.Nil, li.in); err != nil {
			erros = append(erros, cadastros.LinhaErro{Linha: l.Linha, Nome: l.Nome, Erros: cadastros.Mensagens(err)})
			continue
		}
		ok++
	}
	err = s.db.Tx(ctx, func(tx pgx.Tx) error {
		if err := (importacao.Repo{}).Concluir(ctx, tx, id, ok, erros); err != nil {
			return err
		}
		out, _, _, err = carregar(ctx, tx, id)
		return err
	})
	return out, err
}

func (s *Service) ObterImportacao(ctx context.Context, id uuid.UUID) (cadastros.Importacao, error) {
	var out cadastros.Importacao
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		var err error
		out, _, _, err = carregar(ctx, tx, id)
		return err
	})
	return out, err
}

func (s *Service) HistoricoImportacoes(ctx context.Context, tipo Tipo) ([]cadastros.Importacao, error) {
	if err := perms.Require(ctx, tipo.perm("importar")); err != nil {
		return nil, err
	}
	var out []cadastros.Importacao
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		var err error
		out, err = importacao.Repo{}.Listar(ctx, tx, string(tipo), 50)
		return err
	})
	return nonNil(out), err
}

func (s *Service) ModeloPlanilha(tipo Tipo) ([]byte, string, error) {
	if tipo == Servico {
		header := []string{"Nome", "Código", "Valor de custo", "Valor de venda", "Comissão", "Descrição"}
		ex := [][]string{{"Instalação de ar-condicionado", "", "80,00", "250,00", "5", "Inclui suporte e vácuo"}, {"Visita técnica", "", "", "90,00", "", ""}}
		b, err := planilha.ToXLSX("Serviços", header, ex)
		return b, "modelo-servicos.xlsx", err
	}
	header := []string{"Nome", "Código", "Código de barras", "Grupo", "Unidade", "Custo", "Valor de venda", "Estoque", "Estoque mínimo", "NCM", "CEST", "Origem", "Peso bruto", "Descrição"}
	ex := [][]string{
		{"Água mineral com gás 500 ml", "", "7896000000019", "Bebidas", "UN", "1,20", "2,50", "48", "12", "22011000", "", "0", "0,52", ""},
		{"Biscoito recheado chocolate 130 g", "", "", "Mercearia", "PCT", "1,80", "3,49", "30", "6", "19053100", "", "0", "0,14", ""},
	}
	b, err := planilha.ToXLSX("Produtos", header, ex)
	return b, "modelo-produtos.xlsx", err
}

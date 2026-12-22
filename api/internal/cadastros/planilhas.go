package cadastros

import (
	"context"
	"errors"
	"fmt"
	"nitrous/api/internal/platform/acessolog"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"nitrous/api/internal/aprovacao"
	"nitrous/api/internal/platform/acesso"
	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/authctx"
	"nitrous/api/internal/platform/br"
	"nitrous/api/internal/platform/db"
	"nitrous/api/internal/platform/importacao"
	"nitrous/api/internal/platform/num"
	"nitrous/api/internal/platform/perms"
	"nitrous/api/internal/platform/planilha"
)

// ---------- Exportação ----------

func (s *Service) Exportar(ctx context.Context, papel Papel, f Filtro, formato string, ps aprovacao.PedidoSaida) ([]byte, string, error) {
	if err := perms.Require(ctx, papel.perm("exportar")); err != nil {
		return nil, "", err
	}
	header, linhas, err := s.tabelaExportacao(ctx, papel, f, 100)
	if err != nil {
		return nil, "", err
	}
	// guarda único de exportação (motivo, aprovação presa ao conteúdo, marca): a lista de clientes e fornecedores também sai por aqui
	origem, err := aprovacao.NewService(s.db).ProtegerSaida(ctx, aprovacao.Saida{Modulo: "cadastros", Titulo: papel.Nome() + "s", Cabecalho: header, Linhas: linhas, Motivo: ps.Motivo, Pedir: ps.Pedir})
	if err != nil || ps.Pedir {
		return nil, "", err
	}
	nome := papel.Plural() + "-" + br.Hoje()
	if formato == "csv" {
		b, err := toCSV(header, linhas)
		return b, nome + ".csv", err
	}
	b, err := planilha.XLSXComOrigem(papel.Nome()+"s", header, linhas, origem)
	return b, nome + ".xlsx", err
}

// ExportarCSVCompleto gera o CSV do cadastro inteiro (ativos e inativos), sem o teto de páginas da tela: é o que a exportação
// de todos os dados da empresa (EXP-01) usa, com as mesmas colunas e a mesma permissão de «Exportar».
func (s *Service) ExportarCSVCompleto(ctx context.Context, papel Papel) ([]byte, error) {
	if err := perms.Require(ctx, papel.perm("exportar")); err != nil {
		return nil, err
	}
	header, linhas, err := s.tabelaExportacao(ctx, papel, Filtro{}, 0)
	if err != nil {
		return nil, err
	}
	return toCSV(header, linhas)
}

// tabelaExportacao devolve o cabeçalho e as linhas da exportação. maxPaginas limita as páginas de 500 lidas (0 = sem limite).
func (s *Service) tabelaExportacao(ctx context.Context, papel Papel, f Filtro, maxPaginas int) ([]string, [][]string, error) {
	header := []string{"Código", "Tipo", "Nome / fantasia", "Razão social", "CPF/CNPJ", "E-mail", "Telefone", "Celular", "Cidade", "UF", "Vendedor", "Ativo", "Cadastrado em"}
	if papel == Transportadora {
		header = append(header[:10], header[11:]...)
	}
	var linhas [][]string
	var extras []CampoExtra
	if err := s.db.Tx(ctx, func(tx pgx.Tx) (err error) {
		extras, err = extrasDe(ctx, tx, string(papel))
		return err
	}); err != nil {
		return nil, nil, err
	}
	for _, d := range extras {
		header = append(header, d.Nome)
	}
	f.PerPage, f.Page = 500, 1
	for {
		itens, total, err := s.Listar(ctx, papel, f)
		if err != nil {
			return nil, nil, err
		}
		for _, p := range acesso.Moldar(ctx, itens) { // PERM-17: a planilha leva o mesmo que a tela mostra
			l := []string{fmt.Sprint(p.Codigo), p.TipoPessoa, p.Nome, p.RazaoSocial, p.DocumentoFormatado, p.Email, p.Telefone, p.Celular, p.Cidade, p.UF, p.VendedorNome,
				map[bool]string{true: "Sim", false: "Não"}[p.Ativo], br.DataBRDe(p.CriadoEm)}
			if papel == Transportadora {
				l = append(l[:10], l[11:]...)
			}
			for _, d := range extras {
				l = append(l, TextoExtra(d, p.CamposExtras[d.ID.String()]))
			}
			linhas = append(linhas, l)
		}
		if f.Page*f.PerPage >= total || (maxPaginas > 0 && f.Page >= maxPaginas) {
			break
		}
		f.Page++
	}
	semColunasOcultas(ctx, &header, linhas)
	if err := acessolog.Arquivo(ctx, s.db, "cadastros", papel.Plural(), "planilha", len(linhas)); err != nil {
		return nil, nil, err
	}
	return header, linhas, nil
}

// semColunasOcultas tira do arquivo a coluna inteira de uma classe oculta para quem exporta (PERM-17, §13.3).
func semColunasOcultas(ctx context.Context, header *[]string, linhas [][]string) {
	var fica []int
	for i, h := range *header {
		if c := acesso.ClasseDaColuna(h); c == "" || acesso.ModoCampo(ctx, c) != acesso.CampoOcultar {
			fica = append(fica, i)
		}
	}
	if len(fica) == len(*header) {
		return
	}
	tirar := func(l []string) []string {
		out := make([]string, len(fica))
		for j, i := range fica {
			out[j] = l[i]
		}
		return out
	}
	*header = tirar(*header)
	for i := range linhas {
		linhas[i] = tirar(linhas[i])
	}
}

func (s *Service) ExportarEmails(ctx context.Context, ps aprovacao.PedidoSaida) ([]byte, string, error) {
	if err := perms.Require(ctx, "cadastros.clientes.exportar"); err != nil {
		return nil, "", err
	}
	if acesso.ModoCampo(ctx, acesso.ClasseContato) == acesso.CampoOcultar {
		return nil, "", apperr.Forbidden("O seu acesso não mostra o contato dos clientes.")
	}
	var linhas [][]string
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		c := db.NovasCondicoes("p.papel = 'cliente'", "p.deleted_at IS NULL", "p.ativo", "coalesce(p.email,'') <> ''")
		pred, err := acesso.Escopo(ctx, tx, acesso.DomClientes, acesso.OpVer) // PERM-05: só a carteira da pessoa, se a empresa ligou o escopo
		if err != nil {
			return err
		}
		pred.Aplicar(c, "p")
		rows, err := tx.Query(ctx, `SELECT p.nome, p.email FROM pessoas p `+c.Clausula()+` ORDER BY p.nome`, c.Args...)
		if err != nil {
			return err
		}
		for rows.Next() {
			var n, e string
			if err := rows.Scan(&n, &e); err != nil {
				return err
			}
			if acesso.Restrito(ctx, acesso.ClasseContato) { // PERM-17: mascarado também no arquivo
				e = acesso.Mascarar("email", e)
			}
			linhas = append(linhas, []string{n, e})
		}
		return rows.Err()
	})
	if err != nil {
		return nil, "", err
	}
	// guarda único de exportação (PERM-18): a lista de e-mails também passa por motivo, limite e aprovação
	header := []string{"Nome", "E-mail"}
	origem, err := aprovacao.NewService(s.db).ProtegerSaida(ctx, aprovacao.Saida{Modulo: "cadastros", Titulo: "E-mails dos clientes", Cabecalho: header, Linhas: linhas, Motivo: ps.Motivo, Pedir: ps.Pedir})
	if err != nil || ps.Pedir {
		return nil, "", err
	}
	if err := acessolog.Arquivo(ctx, s.db, "cadastros", "clientes", "csv", len(linhas)); err != nil {
		return nil, "", err
	}
	if origem != "" {
		// PRINT-02: o CSV não tem aba; a origem vai na última linha, só quando a empresa pede a identificação
		linhas = append(linhas, []string{"Exportado por " + origem, ""})
	}
	b, err := toCSV(header, linhas)
	return b, "emails-clientes-" + br.Hoje() + ".csv", err
}

func toCSV(header []string, linhas [][]string) ([]byte, error) { return planilha.ToCSV(header, linhas) }

func toXLSX(aba string, header []string, linhas [][]string) ([]byte, error) {
	return planilha.ToXLSX(aba, header, linhas)
}

// ---------- Importação (assistente: envio → mapeamento → conferência → importação) ----------

// Os tipos da importação moram em platform/importacao (motor comum da tabela `importacoes`, DUP-151); os apelidos mantêm os nomes
// que itens e financeiro já usam.
type (
	CampoImport = importacao.CampoImport
	Importacao  = importacao.Importacao
	LinhaErro   = importacao.LinhaErro
)

var camposImport = []struct {
	CampoImport
	sinonimos []string
}{
	{CampoImport{Chave: "tipo_pessoa", Nome: "Tipo de pessoa (PF/PJ/EX)"}, []string{"tipo", "tipo pessoa", "tipo de pessoa", "pessoa"}},
	{CampoImport{Chave: "nome", Nome: "Nome / nome fantasia"}, []string{"nome", "nome fantasia", "fantasia", "cliente", "fornecedor", "transportadora", "apelido"}},
	{CampoImport{Chave: "razao_social", Nome: "Razão social"}, []string{"razao social", "razao", "nome empresarial"}},
	{CampoImport{Chave: "documento", Nome: "CPF/CNPJ"}, []string{"cpf", "cnpj", "cpf/cnpj", "cnpj/cpf", "documento", "doc", "cpf cnpj"}},
	{CampoImport{Chave: "rg", Nome: "RG"}, []string{"rg", "identidade"}},
	{CampoImport{Chave: "data_nascimento", Nome: "Data de nascimento"}, []string{"nascimento", "data de nascimento", "data nascimento", "aniversario"}},
	{CampoImport{Chave: "ie", Nome: "Inscrição estadual"}, []string{"ie", "inscricao estadual", "insc estadual", "insc. estadual"}},
	{CampoImport{Chave: "im", Nome: "Inscrição municipal"}, []string{"im", "inscricao municipal"}},
	{CampoImport{Chave: "email", Nome: "E-mail"}, []string{"email", "e-mail", "e mail", "correio"}},
	{CampoImport{Chave: "telefone", Nome: "Telefone"}, []string{"telefone", "fone", "tel", "telefone comercial", "telefone fixo"}},
	{CampoImport{Chave: "celular", Nome: "Celular"}, []string{"celular", "cel", "whatsapp", "telefone celular", "movel"}},
	{CampoImport{Chave: "site", Nome: "Site"}, []string{"site", "website", "url"}},
	{CampoImport{Chave: "responsavel", Nome: "Responsável"}, []string{"responsavel", "contato"}},
	{CampoImport{Chave: "cep", Nome: "CEP"}, []string{"cep"}},
	{CampoImport{Chave: "logradouro", Nome: "Logradouro"}, []string{"logradouro", "endereco", "rua", "endereço"}},
	{CampoImport{Chave: "numero", Nome: "Número"}, []string{"numero", "nº", "n", "num"}},
	{CampoImport{Chave: "complemento", Nome: "Complemento"}, []string{"complemento", "compl"}},
	{CampoImport{Chave: "bairro", Nome: "Bairro"}, []string{"bairro"}},
	{CampoImport{Chave: "cidade", Nome: "Cidade"}, []string{"cidade", "municipio"}},
	{CampoImport{Chave: "uf", Nome: "UF"}, []string{"uf", "estado"}},
	{CampoImport{Chave: "limite_credito", Nome: "Limite de crédito"}, []string{"limite", "limite de credito", "limite credito"}},
	{CampoImport{Chave: "observacoes", Nome: "Observações"}, []string{"observacoes", "observacao", "obs"}},
}

type Previa struct {
	Total     int           `json:"total"`
	Validas   int           `json:"validas"`
	Invalidas int           `json:"invalidas"`
	Linhas    []LinhaPrevia `json:"linhas"`
}

type LinhaPrevia struct {
	Linha     int      `json:"linha"`
	Nome      string   `json:"nome"`
	Documento string   `json:"documento" sensivel:"pessoal"`
	Tipo      string   `json:"tipo"`
	Cidade    string   `json:"cidade"`
	Valida    bool     `json:"valida"`
	Erros     []string `json:"erros"`
}

func lerPlanilha(nome string, data []byte, maxLinhas int) ([][]string, error) {
	var rows [][]string
	ehCSV := strings.HasSuffix(strings.ToLower(nome), ".csv")
	if ehCSV {
		var err error
		if rows, err = lerCSVCadastro(data, maxLinhas); err != nil {
			return nil, err
		}
	} else {
		var err error
		if rows, err = lerXLSX(data, maxLinhas); err != nil {
			return nil, err
		}
	}
	var out [][]string
	for _, r := range rows {
		r, err := ajustarLinha(r)
		if err != nil {
			return nil, err
		}
		vazia := true
		for i := range r {
			if ehCSV {
				// O CSV exportado pelo sistema traz «'=1+1» (planilha.SeguroCSV): a importação devolve o valor de antes.
				r[i] = planilha.DesfazerSeguroCSV(r[i])
			}
			r[i] = strings.TrimSpace(r[i])
			vazia = vazia && r[i] == ""
		}
		if !vazia {
			out = append(out, r)
		}
	}
	if len(out) < 2 {
		return nil, apperr.InvalidMsg("A planilha precisa ter uma linha de cabeçalho e pelo menos uma linha de dados.")
	}
	if len(out) > maxLinhas+1 {
		return nil, apperr.InvalidMsg(fmt.Sprintf("Envie no máximo %s linhas por vez.", br.MilharInt(maxLinhas)))
	}
	return out, nil
}

// Limites do registro do CSV (o registro é o que o csv.Reader monta de uma vez, e pode ter várias linhas físicas, pois o
// campo entre aspas guarda quebras de linha). 64 KB cabem 200 colunas de texto com folga e já limitam a memória do registro (no
// máximo 64 mil campos). O limite de separadores é a largura do Excel (16.384): são as colunas vazias que uma planilha suja deixa
// no fim da linha (ajustarLinha corta e recusa só o que tem conteúdo além da coluna 200).
const (
	maxRegistroCSV      = 64 << 10
	maxSeparadoresCSV   = 16384
	msgRegistroCSVLongo = "O CSV tem uma linha (ou um campo entre aspas com quebras de linha) com mais de 64 KB ou com mais de 16.384 colunas. Confira o separador de colunas, as aspas e o arquivo."
)

// lerCSVCadastro lê o CSV do assistente de importação com o leitor comum (planilha.LerCSV): UTF-8 ou Windows-1252, ";" ou ",",
// com os tetos de registro e de linhas daqui. As mensagens são as de sempre.
func lerCSVCadastro(data []byte, maxLinhas int) ([][]string, error) {
	rows, err := planilha.LerCSV(data, planilha.OpcoesCSV{
		SepPadrao: ',', Latin1: true, RecusarBinario: true,
		MaxRegistroBytes: maxRegistroCSV, MaxSeparadores: maxSeparadoresCSV, MaxRegistros: maxLinhas + 1,
		Registro: ajustarLinha,
	})
	switch {
	case errors.Is(err, planilha.ErrCSVBinario):
		return nil, apperr.InvalidMsg("O arquivo não é um CSV de texto. Envie um arquivo .xlsx ou .csv.")
	case errors.Is(err, planilha.ErrCSVRegistroLongo):
		return nil, apperr.InvalidMsg(msgRegistroCSVLongo)
	case errors.Is(err, planilha.ErrCSVMuitosRegistro):
		return nil, apperr.InvalidMsg(fmt.Sprintf("Envie no máximo %s linhas por vez.", br.MilharInt(maxLinhas)))
	case errors.Is(err, planilha.ErrCSVIlegivel):
		return nil, apperr.InvalidMsg("Não conseguimos ler o CSV. Confira o arquivo.")
	}
	return rows, err
}

// CampoComSinonimos liga a chave de um campo de importação aos cabeçalhos
// (já normalizados por br.Normalize) que a sugerem.
type CampoComSinonimos struct {
	Chave     string
	Sinonimos []string
}

// SugerirMapeamento sugere a coluna certa para cada campo: o cabeçalho
// normalizado igual a um sinônimo liga a coluna à chave; cada chave é usada
// uma vez (a primeira coluna ganha). aceita (opcional) filtra as chaves
// válidas, como o tipo do item. Motor único das importações por planilha
// (cadastros, itens e lançamentos).
func SugerirMapeamento(colunas []string, campos []CampoComSinonimos, aceita func(chave string) bool) map[string]string {
	m := map[string]string{}
	usados := map[string]bool{}
	for _, c := range colunas {
		n := br.Normalize(c)
		for _, ci := range campos {
			if usados[ci.Chave] || (aceita != nil && !aceita(ci.Chave)) {
				continue
			}
			for _, s := range ci.Sinonimos {
				if n == s {
					m[c] = ci.Chave
					usados[ci.Chave] = true
				}
			}
		}
	}
	return m
}

func sugerirMapeamento(colunas []string) map[string]string {
	campos := make([]CampoComSinonimos, 0, len(camposImport))
	for _, c := range camposImport {
		campos = append(campos, CampoComSinonimos{Chave: c.Chave, Sinonimos: c.sinonimos})
	}
	return SugerirMapeamento(colunas, campos, nil)
}

func camposPara(papel Papel) []CampoImport {
	var out []CampoImport
	for _, c := range camposImport {
		if c.Chave == "limite_credito" && papel != Cliente {
			continue
		}
		out = append(out, c.CampoImport)
	}
	return out
}

func (s *Service) IniciarImportacao(ctx context.Context, papel Papel, arquivo string, data []byte) (Importacao, error) {
	if err := perms.Require(ctx, papel.perm("importar")); err != nil {
		return Importacao{}, err
	}
	if err := ConferirTamanhoImportacao(data); err != nil {
		return Importacao{}, err
	}
	rows, err := lerPlanilha(arquivo, data, 5000)
	if err != nil {
		return Importacao{}, err
	}
	imp := Importacao{ID: uuid.Must(uuid.NewV7()), Entidade: string(papel), Arquivo: arquivo, Status: importacao.StatusMapeamento, Colunas: rows[0],
		Mapeamento: sugerirMapeamento(rows[0]), Campos: camposPara(papel), Total: len(rows) - 1, Erros: []LinhaErro{}, CriadoEm: time.Now()}
	imp.Amostra = rows[1:min(len(rows), 6)]
	err = s.db.Tx(ctx, func(tx pgx.Tx) error {
		return importacao.Repo{}.Criar(ctx, tx, importacao.Rascunho{ID: imp.ID, Entidade: imp.Entidade, Arquivo: arquivo, Colunas: imp.Colunas,
			Mapeamento: imp.Mapeamento, Linhas: rows[1:], Total: imp.Total})
	})
	return imp, err
}

func (s *Service) carregarImportacao(ctx context.Context, tx pgx.Tx, id uuid.UUID) (Importacao, [][]string, error) {
	reg, err := importacao.Repo{}.Ler(ctx, tx, id, func(entidade string) error {
		if entidade != string(Cliente) && entidade != string(Fornecedor) && entidade != string(Transportadora) {
			return apperr.NotFound("Importação") // importações de outros módulos têm rotas próprias
		}
		return nil
	})
	if err != nil {
		return reg.Importacao, nil, err
	}
	imp := reg.Importacao
	imp.Campos = camposPara(Papel(imp.Entidade))
	imp.Amostra = reg.Linhas[:min(len(reg.Linhas), 5)]
	return imp, reg.Linhas, nil
}

func linhaParaInput(colunas []string, mapa map[string]string, row []string) PessoaInput {
	v := map[string]string{}
	for i, c := range colunas {
		if campo, ok := mapa[c]; ok && campo != "" && i < len(row) {
			v[campo] = row[i]
		}
	}
	return PessoaDeCampos(v)
}

// PessoaDeCampos monta a pessoa a partir dos campos da planilha (chaves de camposImport: nome, documento, cep, limite_credito…).
func PessoaDeCampos(v map[string]string) PessoaInput {
	in := PessoaInput{Nome: v["nome"], RazaoSocial: v["razao_social"], Documento: v["documento"], RG: v["rg"], IE: v["ie"], IM: v["im"], Email: v["email"],
		Telefone: v["telefone"], Celular: v["celular"], Site: v["site"], Responsavel: v["responsavel"], Observacoes: v["observacoes"]}
	if d := v["data_nascimento"]; d != "" {
		if iso, ok := DataNascimentoDaPlanilha(d); ok {
			in.DataNascimento = iso
		} else {
			in.DataNascimento = d
		}
	}
	if l := v["limite_credito"]; l != "" {
		in.LimiteCredito = num.Ptr(num.DaPlanilha(l)) // «1.500» é 1500 e «1500.5» é 1500,5 (ROB-142)
	}
	tipo := strings.ToUpper(strings.TrimSpace(v["tipo_pessoa"]))
	switch {
	case tipo == "PF" || strings.HasPrefix(tipo, "PESSOA F") || tipo == "F":
		in.TipoPessoa = "PF"
	case tipo == "PJ" || strings.HasPrefix(tipo, "PESSOA J") || tipo == "J":
		in.TipoPessoa = "PJ"
	case tipo == "EX" || strings.HasPrefix(tipo, "ESTRANG"):
		in.TipoPessoa = "EX"
	case len(br.Doc(in.Documento)) == 11 && br.Doc(in.Documento) == br.Digits(in.Documento):
		in.TipoPessoa = "PF"
	default:
		in.TipoPessoa = "PJ"
	}
	if in.TipoPessoa == "PJ" && in.Nome == "" {
		in.Nome = in.RazaoSocial
	}
	if strings.EqualFold(strings.TrimSpace(in.IE), "isento") {
		in.IE, in.IEIsento = "", true
	}
	if v["cep"]+v["logradouro"]+v["cidade"] != "" {
		in.Enderecos = []Endereco{{Principal: true, CEP: v["cep"], Logradouro: v["logradouro"], Numero: v["numero"], Complemento: v["complemento"], Bairro: v["bairro"], Cidade: v["cidade"], UF: v["uf"]}}
	}
	return in
}

func mensagens(err error) []string {
	if e, ok := apperr.As(err); ok && len(e.Fields) > 0 {
		var out []string
		for _, m := range e.Fields {
			out = append(out, m)
		}
		return out
	}
	return []string{err.Error()}
}

// conferir valida todas as linhas sem gravar nada.
func (s *Service) conferir(ctx context.Context, tx pgx.Tx, papel Papel, imp Importacao, rows [][]string) (Previa, []PessoaInput, error) {
	p := Previa{Total: len(rows), Linhas: []LinhaPrevia{}}
	inputs := make([]PessoaInput, len(rows))
	vistos := map[string]int{}
	var bloqueio bool
	// O padrão (bloquear) vale só quando a leitura não acha linha; erro de banco volta (ROB-51).
	achou, err := db.Opcional(tx.QueryRow(ctx, `SELECT coalesce((SELECT bloquear_documento_repetido FROM tenant_config),true)`), &bloqueio)
	if err != nil {
		return p, inputs, err
	}
	if !achou {
		bloqueio = true
	}
	for i, row := range rows {
		in := linhaParaInput(imp.Colunas, imp.Mapeamento, row)
		l := LinhaPrevia{Linha: i + 2, Nome: in.Nome, Tipo: in.TipoPessoa}
		limparControles(&in)
		err := s.validar(ctx, tx, papel, &in)
		if err != nil {
			l.Erros = mensagens(err)
		} else if in.Documento != "" {
			if prev, dup := vistos[in.Documento]; dup && bloqueio {
				l.Erros = []string{fmt.Sprintf("Documento repetido na planilha (linha %d).", prev)}
			} else if err := checarDuplicado(ctx, tx, papel, in.Documento, uuid.Nil); err != nil {
				l.Erros = mensagens(err)
			}
			vistos[in.Documento] = i + 2
		}
		l.Documento = br.FormatDoc(in.Documento)
		if len(in.Enderecos) > 0 {
			l.Cidade = strings.TrimSpace(in.Enderecos[0].Cidade + " " + in.Enderecos[0].UF)
		}
		l.Valida = len(l.Erros) == 0
		if l.Valida {
			p.Validas++
			inputs[i] = in
		} else {
			p.Invalidas++
		}
		p.Linhas = append(p.Linhas, l)
	}
	return p, inputs, nil
}

func (s *Service) MapearImportacao(ctx context.Context, id uuid.UUID, mapa map[string]string) (Previa, error) {
	var prev Previa
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		imp, rows, err := s.carregarImportacao(ctx, tx, id)
		if err != nil {
			return err
		}
		papel := Papel(imp.Entidade)
		if err := perms.Require(ctx, papel.perm("importar")); err != nil {
			return err
		}
		if err := importacao.ExigirMapeamento(imp.Status); err != nil {
			return err
		}
		limpo, err := planilha.LimparMapeamento(mapa, planilha.RegrasMapeamento{
			Obrigatorios: []planilha.Obrigatorio{{Qualquer: []string{"nome", "razao_social"}, Rotulo: "Nome"}},
		})
		if err != nil {
			return err
		}
		imp.Mapeamento = limpo
		if err := (importacao.Repo{}).GravarMapeamento(ctx, tx, id, limpo); err != nil {
			return err
		}
		prev, _, err = s.conferir(ctx, tx, papel, imp, rows)
		return err
	})
	return prev, err
}

func (s *Service) ConfirmarImportacao(ctx context.Context, id uuid.UUID) (Importacao, error) {
	pr := authctx.Atual(ctx)
	var out Importacao
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		imp, rows, err := s.carregarImportacao(ctx, tx, id)
		if err != nil {
			return err
		}
		papel := Papel(imp.Entidade)
		if err := perms.Require(ctx, papel.perm("importar")); err != nil {
			return err
		}
		if err := importacao.ExigirMapeamento(imp.Status); err != nil {
			return err
		}
		prev, inputs, err := s.conferir(ctx, tx, papel, imp, rows)
		if err != nil {
			return err
		}
		erros := []LinhaErro{}
		ok := 0
		for i, l := range prev.Linhas {
			if !l.Valida {
				erros = append(erros, LinhaErro{Linha: l.Linha, Nome: l.Nome, Erros: l.Erros})
				continue
			}
			// savepoint: uma linha com problema não derruba as outras
			err := db.ComSavepoint(ctx, tx, func(sp pgx.Tx) error {
				_, e := criarTx(ctx, sp, s, papel, inputs[i], pr)
				return e
			})
			if db.FalhaDoSavepoint(err) {
				return err
			}
			if err != nil {
				erros = append(erros, LinhaErro{Linha: l.Linha, Nome: l.Nome, Erros: mensagens(err)})
				continue
			}
			ok++
		}
		if err := (importacao.Repo{}).Concluir(ctx, tx, id, ok, erros); err != nil {
			return err
		}
		out, _, err = s.carregarImportacao(ctx, tx, id)
		return err
	})
	return out, err
}

func (s *Service) ObterImportacao(ctx context.Context, id uuid.UUID) (Importacao, error) {
	var out Importacao
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		var err error
		out, _, err = s.carregarImportacao(ctx, tx, id)
		if err == nil {
			err = perms.Require(ctx, Papel(out.Entidade).perm("importar"))
		}
		return err
	})
	return out, err
}

func (s *Service) HistoricoImportacoes(ctx context.Context, papel Papel) ([]Importacao, error) {
	if err := perms.Require(ctx, papel.perm("importar")); err != nil {
		return nil, err
	}
	var out []Importacao
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		var err error
		out, err = importacao.Repo{}.Listar(ctx, tx, string(papel), 50)
		return err
	})
	return out, err
}

func (s *Service) ModeloPlanilha(papel Papel) ([]byte, string, error) {
	header := []string{"Tipo", "Nome", "Razão social", "CPF/CNPJ", "Inscrição estadual", "E-mail", "Telefone", "Celular", "CEP", "Endereço", "Número", "Complemento", "Bairro", "Cidade", "UF", "Observações"}
	ex := [][]string{
		{"PJ", "Mercadinho Bom Preço", "Mercadinho Bom Preço Ltda", "04.221.987/0001-25", "203887769", "compras@bompreco.com.br", "(75) 3221-6181", "", "44001-000", "Rua das Flores", "120", "", "Centro", "Feira de Santana", "BA", ""},
		{"PF", "Ana Paula Ribeiro", "", "123.456.789-09", "", "ana@email.com", "", "(75) 99104-9960", "44002-100", "Av. Getúlio Vargas", "45", "Apto 3", "Centro", "Feira de Santana", "BA", "Prefere WhatsApp"},
		{"EX", "John Smith", "", "P1234567", "", "john@email.com", "", "+1 555 0100", "", "", "", "", "", "", "", "Cliente estrangeiro"},
	}
	b, err := toXLSX("Modelo", header, ex)
	return b, "modelo-" + papel.Plural() + ".xlsx", err
}

// MaxImportacao é o teto da planilha de importação (cadastros, itens e lançamentos do financeiro), conferido no service
// por ConferirTamanhoImportacao: o handler lê até MaxImportacao+1 (httpapi.LerUpload) e o MCP chama o mesmo service.
const MaxImportacao = 10 << 20

// ConferirTamanhoImportacao recusa a planilha que passa de MaxImportacao, com a mesma mensagem em todos os módulos.
func ConferirTamanhoImportacao(data []byte) error {
	if len(data) > MaxImportacao {
		return apperr.InvalidMsg("O arquivo passa de 10 MB.")
	}
	return nil
}

// Utilitários de planilha usados também por outros módulos (ex.: Itens).
func LerPlanilha(nome string, data []byte) ([][]string, error) { return lerPlanilha(nome, data, 5000) }

// LerPlanilhaAte lê XLSX ou CSV (UTF-8 ou Latin-1, separador ; ou ,) aceitando até maxLinhas linhas de dados.
func LerPlanilhaAte(nome string, data []byte, maxLinhas int) ([][]string, error) {
	return lerPlanilha(nome, data, maxLinhas)
}
func Mensagens(err error) []string { return mensagens(err) }

package contabilidade

import (
	"bytes"
	"context"
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/audit"
	"nitrous/api/internal/platform/br"
	"nitrous/api/internal/platform/db"
	"nitrous/api/internal/platform/perms"
	"nitrous/api/internal/platform/planilha"
	"nitrous/api/internal/platform/texto"
)

// CT-06: de-para do plano de contas da empresa para o do contador. O plano da empresa é de pagamentos e recebimentos (não é partida
// dobrada); aqui cada conta analítica e cada conta bancária recebe o código da conta equivalente no sistema do contador. Esse código
// preenche o COD_CTA dos SPED (bloco F100 e 0500 da EFD Contribuições) e as contas da exportação contábil. Contas que a empresa não
// tem (clientes, fornecedores, impostos a recolher...) ficam nas «contas de apoio».

// ChavesApoio são as contas de apoio, na ordem em que aparecem na tela.
var ChavesApoio = []struct{ Chave, Nome string }{
	{"clientes", "Clientes (a receber)"},
	{"fornecedores", "Fornecedores (a pagar)"},
	{"receita_vendas", "Receita de vendas"},
	{"receita_servicos", "Receita de serviços"},
	{"compras_estoque", "Compras de mercadorias / estoque"},
	{"despesas_credito", "Despesas com direito a crédito (PIS/Cofins)"},
	{"icms_recolher", "ICMS a recolher"},
	{"pis_recolher", "PIS a recolher"},
	{"cofins_recolher", "Cofins a recolher"},
}

func chaveApoioValida(c string) bool {
	for _, x := range ChavesApoio {
		if x.Chave == c {
			return true
		}
	}
	return false
}

type cta struct{ Cod, Nome string }

// mapaDePara é o de-para carregado numa transação, para quem gera arquivo.
type mapaDePara struct {
	plano map[uuid.UUID]cta
	banco map[uuid.UUID]cta
	apoio map[string]cta
}

func carregarDePara(ctx context.Context, tx pgx.Tx) (mapaDePara, error) {
	m := mapaDePara{plano: map[uuid.UUID]cta{}, banco: map[uuid.UUID]cta{}, apoio: map[string]cta{}}
	rows, err := tx.Query(ctx, `SELECT plano_conta_id, conta_bancaria_id, cod_cta, nome_cta FROM contab_depara`)
	if err != nil {
		return m, err
	}
	for rows.Next() {
		var p, b *uuid.UUID
		var c cta
		if err := rows.Scan(&p, &b, &c.Cod, &c.Nome); err != nil {
			rows.Close()
			return m, err
		}
		if p != nil {
			m.plano[*p] = c
		}
		if b != nil {
			m.banco[*b] = c
		}
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return m, err
	}
	rows, err = tx.Query(ctx, `SELECT chave, cod_cta, nome_cta FROM contab_contas_apoio`)
	if err != nil {
		return m, err
	}
	for rows.Next() {
		var k string
		var c cta
		if err := rows.Scan(&k, &c.Cod, &c.Nome); err != nil {
			rows.Close()
			return m, err
		}
		m.apoio[k] = c
	}
	rows.Close()
	return m, rows.Err()
}

// apoioOu devolve o código da conta de apoio ou o texto padrão (o nome genérico da exportação) quando ainda não foi mapeada.
func (m mapaDePara) apoioOu(chave, padrao string) string {
	if c, ok := m.apoio[chave]; ok && c.Cod != "" {
		return c.Cod
	}
	return padrao
}

// ---------- API ----------

type ContabDeParaLinha struct {
	Origem  string    `json:"origem" enum:"plano_conta,conta_bancaria"`
	ID      uuid.UUID `json:"id"`
	Codigo  string    `json:"codigo" doc:"Código na empresa"`
	Nome    string    `json:"nome"`
	Tipo    string    `json:"tipo" enum:"pagamento,recebimento,banco"`
	CodCta  string    `json:"cod_cta" doc:"Código da conta no plano do contador; vazio: ainda sem de-para"`
	NomeCta string    `json:"nome_cta"`
	EmUso   bool      `json:"em_uso" doc:"Teve lançamento ou baixa nos últimos 12 meses"`
	gravada bool      // tem mapeamento no banco; o «código contábil» da conta bancária, sozinho, não conta
}

type ContabApoioLinha struct {
	Chave   string `json:"chave" enum:"clientes,fornecedores,receita_vendas,receita_servicos,compras_estoque,despesas_credito,icms_recolher,pis_recolher,cofins_recolher"`
	Nome    string `json:"nome"`
	CodCta  string `json:"cod_cta"`
	NomeCta string `json:"nome_cta"`
}

type ContabDePara struct {
	Contas       []ContabDeParaLinha `json:"contas"`
	Apoio        []ContabApoioLinha  `json:"apoio"`
	Total        int                 `json:"total"`
	Mapeadas     int                 `json:"mapeadas"`
	EmUsoSemMapa int                 `json:"em_uso_sem_mapa" doc:"Contas com movimento recente e sem de-para: entram na pendência do fechamento"`
	ApoioSemMapa int                 `json:"apoio_sem_mapa"`
}

func (s *Service) exigirDePara(ctx context.Context, escrita bool) error {
	if escrita {
		if _, err := contadorEmpresa(ctx, EscArquivos); err != nil {
			return err
		}
	}
	_, err := contadorEmpresa(ctx, EscFinanceiro)
	return err
}

// DePara lista as contas analíticas do plano e as contas bancárias com o código do contador (vazio = sem de-para).
func (s *Service) DePara(ctx context.Context) (ContabDePara, error) {
	if err := s.exigirDePara(ctx, false); err != nil {
		return ContabDePara{}, err
	}
	out := ContabDePara{Contas: []ContabDeParaLinha{}, Apoio: []ContabApoioLinha{}}
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		var err error
		out, err = lerDePara(ctx, tx)
		return err
	})
	return out, err
}

func lerDePara(ctx context.Context, tx pgx.Tx) (ContabDePara, error) {
	out := ContabDePara{Contas: []ContabDeParaLinha{}, Apoio: []ContabApoioLinha{}}
	m, err := carregarDePara(ctx, tx)
	if err != nil {
		return out, err
	}
	rows, err := tx.Query(ctx, `SELECT pc.id, pc.codigo, pc.nome, pc.movimentacao,
			EXISTS (SELECT 1 FROM lancamentos l WHERE l.plano_conta_id = pc.id AND l.deleted_at IS NULL AND l.competencia >= (current_date - interval '12 months'))
		FROM plano_contas pc WHERE pc.ativo AND pc.nivel = 3 ORDER BY pc.movimentacao DESC, pc.codigo`)
	if err != nil {
		return out, err
	}
	for rows.Next() {
		l := ContabDeParaLinha{Origem: "plano_conta"}
		var mov string
		if err := rows.Scan(&l.ID, &l.Codigo, &l.Nome, &mov, &l.EmUso); err != nil {
			rows.Close()
			return out, err
		}
		l.Tipo = mov
		if c, ok := m.plano[l.ID]; ok {
			l.CodCta, l.NomeCta, l.gravada = c.Cod, c.Nome, true
		}
		out.Contas = append(out.Contas, l)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return out, err
	}
	rows, err = tx.Query(ctx, `SELECT cb.id, cb.codigo_contabil, cb.nome, true FROM contas_bancarias cb WHERE cb.ativo ORDER BY cb.nome`)
	if err != nil {
		return out, err
	}
	for rows.Next() {
		l := ContabDeParaLinha{Origem: "conta_bancaria", Tipo: "banco"}
		var legado string
		if err := rows.Scan(&l.ID, &legado, &l.Nome, &l.EmUso); err != nil {
			rows.Close()
			return out, err
		}
		l.Codigo = legado
		if c, ok := m.banco[l.ID]; ok {
			l.CodCta, l.NomeCta, l.gravada = c.Cod, c.Nome, true
		} else if legado != "" {
			l.CodCta = legado // o «código contábil» que a empresa já guardava na conta bancária vale até o contador mapear
		}
		out.Contas = append(out.Contas, l)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return out, err
	}
	for _, a := range ChavesApoio {
		l := ContabApoioLinha{Chave: a.Chave, Nome: a.Nome}
		if c, ok := m.apoio[a.Chave]; ok {
			l.CodCta, l.NomeCta = c.Cod, c.Nome
		} else {
			out.ApoioSemMapa++
		}
		out.Apoio = append(out.Apoio, l)
	}
	out.Total = len(out.Contas)
	for _, c := range out.Contas {
		if c.CodCta != "" {
			out.Mapeadas++
		} else if c.EmUso {
			out.EmUsoSemMapa++
		}
	}
	return out, nil
}

type ContabDeParaItem struct {
	Origem  string    `json:"origem" enum:"plano_conta,conta_bancaria" doc:"De onde vem a conta. Valores: plano_conta, conta_bancaria."`
	ID      uuid.UUID `json:"id" doc:"Conta do plano ou conta bancária da empresa"`
	CodCta  string    `json:"cod_cta" maxLength:"60" doc:"Vazio remove o de-para"`
	NomeCta string    `json:"nome_cta,omitempty" required:"false" maxLength:"120" doc:"Nome da conta no plano do contador (opcional)"`
}

type ContabApoioItem struct {
	Chave   string `json:"chave" enum:"clientes,fornecedores,receita_vendas,receita_servicos,compras_estoque,despesas_credito,icms_recolher,pis_recolher,cofins_recolher" doc:"Qual conta de apoio do plano do contador. Valores: clientes, fornecedores, receita_vendas, receita_servicos, compras_estoque, despesas_credito, icms_recolher, pis_recolher, cofins_recolher."`
	CodCta  string `json:"cod_cta" maxLength:"60" doc:"Vazio remove a conta"`
	NomeCta string `json:"nome_cta,omitempty" required:"false" maxLength:"120" doc:"Nome da conta no plano do contador (opcional)"`
}

type ContabDeParaInput struct {
	Itens []ContabDeParaItem `json:"itens,omitempty" required:"false" maxItems:"2000" jsonschema:"mapeamentos de conta e histórico (de-para); código vazio remove o mapeamento"`
	Apoio []ContabApoioItem  `json:"apoio,omitempty" required:"false" maxItems:"20" jsonschema:"itens de apoio do plano do contador"`
}

// SalvarDePara grava (ou remove, com código vazio) os mapeamentos. O service confere que cada id é da empresa (RLS + FK composta).
func (s *Service) SalvarDePara(ctx context.Context, in ContabDeParaInput) (ContabDePara, error) {
	p, err := s.salvarDePara(ctx, in)
	return p, err
}

func (s *Service) salvarDePara(ctx context.Context, in ContabDeParaInput) (ContabDePara, error) {
	if err := s.exigirDePara(ctx, true); err != nil {
		return ContabDePara{}, err
	}
	pr, _ := contador(ctx)
	var out ContabDePara
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		n, err := gravarDePara(ctx, tx, in, pr.Nome)
		if err != nil {
			return err
		}
		if err := audit.Log(ctx, tx, "contab_depara", uuid.Must(uuid.NewV7()), "depara_salvo", map[string]any{"itens": n}); err != nil {
			return err
		}
		out, err = lerDePara(ctx, tx)
		return err
	})
	return out, err
}

func gravarDePara(ctx context.Context, tx pgx.Tx, in ContabDeParaInput, quem string) (int, error) {
	// confere de uma vez que todos os ids são da empresa (RLS), em vez de uma consulta por linha
	ids := map[db.Entidade][]uuid.UUID{db.PlanoContas: nil, db.ContasBancarias: nil}
	for _, it := range in.Itens {
		switch it.Origem {
		case "plano_conta":
			ids[db.PlanoContas] = append(ids[db.PlanoContas], it.ID)
		case "conta_bancaria":
			ids[db.ContasBancarias] = append(ids[db.ContasBancarias], it.ID)
		default:
			return 0, apperr.Invalid(map[string]string{"origem": "Use plano_conta ou conta_bancaria."})
		}
	}
	for _, a := range in.Apoio {
		if !chaveApoioValida(a.Chave) {
			return 0, apperr.Invalid(map[string]string{"chave": "Conta de apoio desconhecida."})
		}
	}
	for _, entidade := range slices.Sorted(maps.Keys(ids)) { // ordem fixa: o erro é sempre o da menor entidade (ROB-79)
		lista := ids[entidade]
		todos, err := db.ExistemTodos(ctx, tx, entidade, lista)
		if err != nil {
			return 0, err
		}
		if !todos {
			return 0, apperr.NotFound("Conta")
		}
	}
	var lote pgx.Batch
	for _, it := range in.Itens {
		cod := strings.TrimSpace(it.CodCta)
		col := "plano_conta_id"
		if it.Origem == "conta_bancaria" {
			col = "conta_bancaria_id"
		}
		if cod == "" {
			lote.Queue(`DELETE FROM contab_depara WHERE `+col+` = $1`, it.ID)
			continue
		}
		lote.Queue(`INSERT INTO contab_depara (id, tenant_id, origem, `+col+`, cod_cta, nome_cta, atualizado_por) VALUES ($1, app_tenant(), $2, $3, $4, $5, $6)
			ON CONFLICT (tenant_id, `+col+`) WHERE `+col+` IS NOT NULL DO UPDATE SET cod_cta = EXCLUDED.cod_cta, nome_cta = EXCLUDED.nome_cta, atualizado_por = EXCLUDED.atualizado_por, updated_at = now()`,
			uuid.Must(uuid.NewV7()), it.Origem, it.ID, cod, strings.TrimSpace(it.NomeCta), quem)
	}
	for _, a := range in.Apoio {
		cod := strings.TrimSpace(a.CodCta)
		if cod == "" {
			lote.Queue(`DELETE FROM contab_contas_apoio WHERE chave = $1`, a.Chave)
			continue
		}
		lote.Queue(`INSERT INTO contab_contas_apoio (id, tenant_id, chave, cod_cta, nome_cta, atualizado_por) VALUES ($1, app_tenant(), $2, $3, $4, $5)
			ON CONFLICT (tenant_id, chave) DO UPDATE SET cod_cta = EXCLUDED.cod_cta, nome_cta = EXCLUDED.nome_cta, atualizado_por = EXCLUDED.atualizado_por, updated_at = now()`,
			uuid.Must(uuid.NewV7()), a.Chave, cod, strings.TrimSpace(a.NomeCta), quem)
	}
	n := lote.Len()
	if n == 0 {
		return 0, nil
	}
	br := tx.SendBatch(ctx, &lote)
	for i := 0; i < n; i++ {
		if _, err := br.Exec(); err != nil {
			_ = br.Close()
			return 0, err
		}
	}
	return n, br.Close()
}

// ---------- CSV ----------

// CSVDePara é o arquivo do de-para: origem;codigo_erp;nome_erp;cod_cta;nome_cta (separador ponto e vírgula, UTF-8 com BOM, para o Excel).
// As contas de apoio saem com origem «apoio» e o código da chave em codigo_erp.
func (s *Service) CSVDePara(ctx context.Context) (Arquivo, error) {
	d, err := s.DePara(ctx)
	if err != nil {
		return Arquivo{}, err
	}
	return Arquivo{Nome: "depara_plano_de_contas.csv", Tipo: "text/csv; charset=utf-8", Conteudo: montarCSVDePara(d)}, nil
}

// colunaCSV é uma coluna a mais no CSV do de-para, calculada a partir do COD_CTA da linha.
type colunaCSV struct {
	Nome  string
	Valor func(codCta string) string
}

func montarCSVDePara(d ContabDePara, extras ...colunaCSV) []byte {
	var buf bytes.Buffer
	w := planilha.EscritorCSV(&buf)
	escrever := func(codCta string, campos ...string) {
		for _, x := range extras {
			campos = append(campos, planilha.SeguroTexto(x.Valor(codCta)))
		}
		_ = w.Write(campos)
	}
	cab := []string{"origem", "codigo_erp", "nome_erp", "cod_cta", "nome_cta"}
	for _, x := range extras {
		cab = append(cab, x.Nome)
	}
	_ = w.Write(cab)
	for _, c := range d.Contas {
		escrever(c.CodCta, c.Origem, planilha.SeguroTexto(c.Codigo), planilha.SeguroTexto(c.Nome), planilha.SeguroTexto(c.CodCta), planilha.SeguroTexto(c.NomeCta))
	}
	for _, a := range d.Apoio {
		escrever(a.CodCta, "apoio", a.Chave, a.Nome, planilha.SeguroTexto(a.CodCta), planilha.SeguroTexto(a.NomeCta))
	}
	w.Flush()
	return buf.Bytes()
}

// maxLinhasImportacao limita o arquivo do de-para (o corpo já é limitado a 2 MB).
const maxLinhasImportacao = 5000

type ContabImportarInput struct {
	CSV     string `json:"csv" minLength:"1" maxLength:"2000000" doc:"Conteúdo do arquivo (UTF-8 ou Latin-1 já convertido), com cabeçalho"`
	Modo    string `json:"modo" enum:"depara,plano_contador" doc:"depara: o arquivo exportado desta tela (origem;codigo_erp;nome_erp;cod_cta;nome_cta). plano_contador: o plano do escritório (codigo;nome) para sugerir por nome"`
	Aplicar bool   `json:"aplicar,omitempty" required:"false" doc:"Salvar. Sem esta opção, apenas exibe o que seria feito"`
}

type ContabSugestao struct {
	Origem  string    `json:"origem" enum:"plano_conta,conta_bancaria"`
	ID      uuid.UUID `json:"id"`
	Nome    string    `json:"nome"`
	CodCta  string    `json:"cod_cta"`
	NomeCta string    `json:"nome_cta"`
	Exata   bool      `json:"exata" doc:"Nome igual depois de tirar acentos e maiúsculas; senão, um contém o outro"`
}

type ContabImportacao struct {
	Lidas     int              `json:"lidas"`
	Aplicadas int              `json:"aplicadas"`
	Removidas int              `json:"removidas" doc:"Mapeamentos que serão (ou foram) removidos porque o cod_cta do arquivo veio vazio"`
	Ignoradas int              `json:"ignoradas" doc:"Linhas sem conta correspondente, vazias ou com conta já mapeada (no modo plano_contador)"`
	Avisos    []string         `json:"avisos"`
	Sugestoes []ContabSugestao `json:"sugestoes"`
}

func normNome(s string) string {
	return texto.Espacos(strings.ToLower(br.SemAcento(s)))
}

// lerCSV lê o CSV do de-para com o leitor comum (planilha.LerCSV): ";" , ou tabulação, BOM tirado, sem tetos (o corpo já é
// limitado a 2 MB e maxLinhasImportacao confere as linhas).
func lerCSV(texto string) ([][]string, error) {
	out, err := planilha.LerCSV([]byte(texto), planilha.OpcoesCSV{Tabulacao: true, PontoVirgulaPrimeiro: true})
	if err != nil {
		return nil, apperr.InvalidMsg("Não foi possível ler o arquivo: confira o separador e as aspas.")
	}
	return out, nil
}

// colCSV devolve a coluna i da linha, sem espaços nas pontas nem o apóstrofo da exportação; vazio se a linha é mais curta.
func colCSV(l []string, i int) string {
	if i < len(l) {
		return planilha.DesfazerSeguroCSV(strings.TrimSpace(l[i]))
	}
	return ""
}

// casarDePara decide, sem ir ao banco, o que o arquivo exportado desta tela grava: casa cada linha (sem o cabeçalho) com a conta
// da empresa e conta em out as ignoradas e as remoções. Código vazio para conta sem mapeamento gravado não grava nem remove nada:
// a linha é ignorada e fica fora do lote (ROB-145).
func casarDePara(d ContabDePara, linhas [][]string, out *ContabImportacao) ContabDeParaInput {
	var grava ContabDeParaInput
	// índices montados uma vez: o plano casa pelo código; a conta bancária, pelo nome (ela pode não ter código), primeiro igual ao
	// cadastrado, que é único na empresa, e só depois sem acentos nem maiúsculas
	porCodigo := map[string]ContabDeParaLinha{}
	porNome := map[string][]ContabDeParaLinha{}
	porNomeIgual := map[string][]ContabDeParaLinha{}
	// gravada diz quem tem mapeamento, pelo id da conta ou pela chave de apoio, e acompanha as linhas já lidas do arquivo
	gravada := map[string]bool{}
	for _, c := range d.Contas {
		gravada[c.ID.String()] = c.gravada
		if c.Origem == "plano_conta" {
			if _, ja := porCodigo[c.Codigo]; !ja {
				porCodigo[c.Codigo] = c
			}
		} else if nn := normNome(c.Nome); nn != "" {
			porNome[nn] = append(porNome[nn], c)
			igual := strings.TrimSpace(c.Nome)
			porNomeIgual[igual] = append(porNomeIgual[igual], c)
		}
	}
	for _, a := range d.Apoio {
		gravada[a.Chave] = a.CodCta != ""
	}
	temEfeito := func(chave, cod string) bool {
		if cod == "" {
			if !gravada[chave] {
				out.Ignoradas++
				return false
			}
			out.Removidas++
		}
		gravada[chave] = cod != ""
		return true
	}
	for n, l := range linhas {
		origem, codErp, cod, nome := colCSV(l, 0), colCSV(l, 1), colCSV(l, 3), colCSV(l, 4)
		if origem == "" && codErp == "" {
			out.Ignoradas++
			continue
		}
		if origem == "apoio" {
			if !chaveApoioValida(codErp) {
				out.Avisos = append(out.Avisos, fmt.Sprintf("Linha %d: conta de apoio «%s» desconhecida.", n+2, codErp))
				out.Ignoradas++
				continue
			}
			if temEfeito(codErp, cod) {
				grava.Apoio = append(grava.Apoio, ContabApoioItem{Chave: codErp, CodCta: cod, NomeCta: nome})
			}
			continue
		}
		var c ContabDeParaLinha
		achou := false
		switch origem {
		case "plano_conta":
			c, achou = porCodigo[codErp]
		case "conta_bancaria":
			nomeErp := colCSV(l, 2)
			cands := porNomeIgual[strings.TrimSpace(nomeErp)]
			if len(cands) != 1 {
				cands = porNome[normNome(nomeErp)]
			}
			if len(cands) > 1 {
				// escolher uma delas poderia trocar ou remover o mapeamento da outra
				out.Avisos = append(out.Avisos, fmt.Sprintf("Linha %d: há mais de uma conta bancária com o nome «%s»; use o nome igual ao do cadastro.", n+2, nomeErp))
				out.Ignoradas++
				continue
			}
			if len(cands) == 1 {
				c, achou = cands[0], true
			}
		}
		if !achou {
			out.Avisos = append(out.Avisos, fmt.Sprintf("Linha %d: nenhuma conta da empresa com o código «%s».", n+2, codErp))
			out.Ignoradas++
			continue
		}
		if temEfeito(c.ID.String(), cod) {
			grava.Itens = append(grava.Itens, ContabDeParaItem{Origem: c.Origem, ID: c.ID, CodCta: cod, NomeCta: nome})
		}
	}
	return grava
}

// Importar lê o CSV. Modo «depara»: casa pelo código da empresa e grava. Modo «plano_contador»: casa o nome da conta do escritório com
// o das contas da empresa ainda sem de-para; sem «aplicar» só devolve as sugestões (a pessoa confere), com «aplicar» grava só as exatas.
func (s *Service) ImportarDePara(ctx context.Context, in ContabImportarInput) (ContabImportacao, error) {
	if err := s.exigirDePara(ctx, true); err != nil {
		return ContabImportacao{}, err
	}
	pr, _ := contador(ctx)
	linhas, err := lerCSV(in.CSV)
	if err != nil {
		return ContabImportacao{}, err
	}
	if len(linhas) < 2 {
		return ContabImportacao{}, apperr.InvalidMsg("O arquivo precisa do cabeçalho e de pelo menos uma linha.")
	}
	linhas = linhas[1:]
	if len(linhas) > maxLinhasImportacao {
		return ContabImportacao{}, apperr.InvalidMsg(fmt.Sprintf("O arquivo tem %d linhas; o limite é %d. Divida em partes.", len(linhas), maxLinhasImportacao))
	}
	out := ContabImportacao{Lidas: len(linhas), Avisos: []string{}, Sugestoes: []ContabSugestao{}}
	err = s.db.Tx(ctx, func(tx pgx.Tx) error {
		d, err := lerDePara(ctx, tx)
		if err != nil {
			return err
		}
		var grava ContabDeParaInput
		switch in.Modo {
		case "depara":
			grava = casarDePara(d, linhas, &out)
		case "plano_contador":
			type livre struct {
				c  ContabDeParaLinha
				nn string
			}
			livres := []livre{}
			for _, c := range d.Contas {
				if c.CodCta == "" {
					livres = append(livres, livre{c, normNome(c.Nome)})
				}
			}
			usadas := map[uuid.UUID]bool{}
			for _, l := range linhas {
				cod, nome := colCSV(l, 0), colCSV(l, 1)
				if cod == "" || nome == "" {
					out.Ignoradas++
					continue
				}
				nn := normNome(nome)
				var melhor *ContabDeParaLinha
				exata := false
				for i := range livres {
					c := &livres[i]
					if usadas[c.c.ID] {
						continue
					}
					if c.nn == nn {
						melhor, exata = &c.c, true
						break
					}
					if melhor == nil && len(c.nn) >= 4 && len(nn) >= 4 && (strings.Contains(nn, c.nn) || strings.Contains(c.nn, nn)) {
						melhor = &c.c
					}
				}
				if melhor == nil {
					out.Ignoradas++
					continue
				}
				usadas[melhor.ID] = true
				out.Sugestoes = append(out.Sugestoes, ContabSugestao{Origem: melhor.Origem, ID: melhor.ID, Nome: melhor.Nome, CodCta: cod, NomeCta: nome, Exata: exata})
				if exata {
					grava.Itens = append(grava.Itens, ContabDeParaItem{Origem: melhor.Origem, ID: melhor.ID, CodCta: cod, NomeCta: nome})
				}
			}
		default:
			return apperr.Invalid(map[string]string{"modo": "Use depara ou plano_contador."})
		}
		if !in.Aplicar {
			return nil
		}
		n, err := gravarDePara(ctx, tx, grava, pr.Nome)
		if err != nil {
			return err
		}
		out.Aplicadas = n
		return audit.Log(ctx, tx, "contab_depara", uuid.Must(uuid.NewV7()), "depara_importado", map[string]any{"modo": in.Modo, "aplicadas": n})
	})
	return out, err
}

var _ = perms.Require

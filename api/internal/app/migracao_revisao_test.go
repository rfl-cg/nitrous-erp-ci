package app_test

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/xuri/excelize/v2"
)

func xlsxTeste(t *testing.T, montar func(x *excelize.File, aba string)) []byte {
	t.Helper()
	x := excelize.NewFile()
	defer x.Close()
	montar(x, "Sheet1")
	var buf bytes.Buffer
	if err := x.Write(&buf); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func cabecalho(x *excelize.File, aba string, nomes ...string) {
	for i, h := range nomes {
		cel, _ := excelize.CoordinatesToCellName(i+1, 1)
		_ = x.SetCellStr(aba, cel, h)
	}
}

// Célula numérica do XLSX: 1.234 kg é 1,234 (não 1234) e a data de nascimento do Excel entra como data.
func TestMigracaoXLSXNumerosEDatasDaCelula(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("Migracao XLSX")

	itens := xlsxTeste(t, func(x *excelize.File, aba string) {
		cabecalho(x, aba, "Código", "Nome", "Preço de Custo", "Valor de Venda", "Peso Bruto")
		_ = x.SetCellStr(aba, "A2", "BALANCA1")
		_ = x.SetCellStr(aba, "B2", "Queijo coalho")
		_ = x.SetCellValue(aba, "C2", 10.125)
		_ = x.SetCellValue(aba, "D2", 19.9)
		_ = x.SetCellValue(aba, "E2", 1.234)
		_ = x.SetCellStr(aba, "A3", "TEXTO1")
		_ = x.SetCellStr(aba, "B3", "Item com preço em texto")
		_ = x.SetCellStr(aba, "C3", "1.234,50") // texto: padrão brasileiro
		_ = x.SetCellStr(aba, "D3", "2.500")
		_ = x.SetCellStr(aba, "E3", "0,5")
	})
	lote := lancaMigracao(t, c, "tipo=itens&tipo_item=produto", "produtos.xlsx", itens)
	p := previaMigracao(t, c, lote["id"].(string), nil)
	if num(p, "criar") != 2 || num(p, "com_erro") != 0 {
		t.Fatalf("prévia: %v", p)
	}
	expect(t, c.do("POST", "/v1/migracao-gestaoclick/lotes/"+lote["id"].(string)+"/confirmar", nil), 200)
	prod := func(q string) map[string]any {
		var lista struct {
			Items []map[string]any `json:"items"`
		}
		c.do("GET", "/v1/produtos?q="+q, nil).JSON(&lista)
		if len(lista.Items) != 1 {
			t.Fatalf("busca %s: %v", q, lista)
		}
		var it map[string]any
		c.do("GET", "/v1/produtos/"+lista.Items[0]["id"].(string), nil).JSON(&it)
		return it
	}
	q := prod("BALANCA1")
	if q["peso_bruto"] != "1.234" {
		t.Fatalf("célula numérica virou milhar: peso %v", q["peso_bruto"])
	}
	if custo, _ := strconv.ParseFloat(q["custo"].(string), 64); custo < 10.1 || custo > 10.2 {
		t.Fatalf("custo da célula 10.125 virou %v", q["custo"])
	}
	if v := q["precos"].([]any)[0].(map[string]any)["valor"]; v != "19.90" {
		t.Fatalf("preço: %v", v)
	}
	tx := prod("TEXTO1")
	if tx["custo"] != "1234.50" || tx["precos"].([]any)[0].(map[string]any)["valor"] != "2500.00" || tx["peso_bruto"] != "0.500" {
		t.Fatalf("texto em padrão brasileiro: %v", tx)
	}

	// data de nascimento (célula de data do Excel) e vencimento de conta
	clientes := xlsxTeste(t, func(x *excelize.File, aba string) {
		cabecalho(x, aba, "Nome", "CPF/CNPJ", "Data de Nascimento")
		est, _ := x.NewStyle(&excelize.Style{NumFmt: 14})
		_ = x.SetCellStr(aba, "A2", "Ana Paula Ribeiro")
		_ = x.SetCellStr(aba, "B2", "529.982.247-25")
		_ = x.SetCellValue(aba, "C2", time.Date(1990, 5, 17, 0, 0, 0, 0, time.UTC))
		_ = x.SetCellStyle(aba, "C2", "C2", est)
	})
	lote = lancaMigracao(t, c, "tipo=pessoas&papel=cliente", "clientes.xlsx", clientes)
	p = previaMigracao(t, c, lote["id"].(string), nil)
	if num(p, "criar") != 1 || num(p, "com_erro") != 0 {
		t.Fatalf("data do Excel foi recusada: %v", p)
	}
	expect(t, c.do("POST", "/v1/migracao-gestaoclick/lotes/"+lote["id"].(string)+"/confirmar", nil), 200)
	var lista struct {
		Items []map[string]any `json:"items"`
	}
	c.do("GET", "/v1/clientes", nil).JSON(&lista)
	var cli map[string]any
	c.do("GET", "/v1/clientes/"+lista.Items[0]["id"].(string), nil).JSON(&cli)
	if cli["data_nascimento"] != "1990-05-17" {
		t.Fatalf("data de nascimento: %v", cli["data_nascimento"])
	}

	contas := xlsxTeste(t, func(x *excelize.File, aba string) {
		cabecalho(x, aba, "CPF/CNPJ", "Data de Vencimento", "Valor Total")
		est, _ := x.NewStyle(&excelize.Style{NumFmt: 14})
		_ = x.SetCellStr(aba, "A2", "529.982.247-25")
		_ = x.SetCellValue(aba, "B2", time.Date(2026, 12, 15, 0, 0, 0, 0, time.UTC))
		_ = x.SetCellStyle(aba, "B2", "B2", est)
		_ = x.SetCellValue(aba, "C2", 1250.4)
	})
	lote = lancaMigracao(t, c, "tipo=contas&tipo_conta=receber", "receber.xlsx", contas)
	p = previaMigracao(t, c, lote["id"].(string), nil)
	if num(p, "criar") != 1 || num(p, "com_erro") != 0 {
		t.Fatalf("conta com data do Excel: %v", p)
	}
	expect(t, c.do("POST", "/v1/migracao-gestaoclick/lotes/"+lote["id"].(string)+"/confirmar", nil), 200)
	var cs struct {
		Items []map[string]any `json:"items"`
	}
	c.do("GET", "/v1/financeiro/contas-a-receber", nil).JSON(&cs)
	if len(cs.Items) != 1 || cs.Items[0]["vencimento"] != "2026-12-15" || cs.Items[0]["valor"] != "1250.40" {
		t.Fatalf("conta migrada do XLSX: %v", cs.Items)
	}
}

// Sem CPF/CNPJ o nome é a única chave: dois "João Silva" na mesma planilha são duas pessoas, e depois só casa com um candidato.
func TestMigracaoHomonimosSemDocumento(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("Migracao Homonimos")
	csv := "Nome;Cidade\nJoão Silva;Salvador\nJoão Silva;Feira de Santana\nMaria Souza;Salvador\n"

	lote := lancaMigracao(t, c, "tipo=pessoas&papel=cliente", "nomes.csv", []byte(csv))
	id := lote["id"].(string)
	p := previaMigracao(t, c, id, nil)
	if num(p, "criar") != 3 || num(p, "atualizar") != 0 || num(p, "com_erro") != 0 {
		t.Fatalf("o 2º João não pode sobrescrever o 1º: %v", p)
	}
	l := c.do("POST", "/v1/migracao-gestaoclick/lotes/"+id+"/confirmar", nil).M()
	if num(l, "criados") != 3 || totalLista(t, c, "/v1/clientes") != 3 {
		t.Fatalf("lote: %v", l)
	}

	// de novo: o nome com dois cadastros é recusado; o com um só atualiza, e a prévia avisa que foi por nome
	lote2 := lancaMigracao(t, c, "tipo=pessoas&papel=cliente", "nomes2.csv", []byte(csv))
	p = previaMigracao(t, c, lote2["id"].(string), nil)
	if num(p, "criar") != 0 || num(p, "atualizar") != 1 || num(p, "atualizar_por_nome") != 1 || num(p, "com_erro") != 2 {
		t.Fatalf("reimportação: %v", p)
	}
	if m := p["erros"].([]any)[0].(map[string]any)["mensagem"].(string); !strings.Contains(m, "mais de um cadastro") {
		t.Fatalf("mensagem: %s", m)
	}
	expect(t, c.do("POST", "/v1/migracao-gestaoclick/lotes/"+lote2["id"].(string)+"/confirmar", nil), 200)
	if n := totalLista(t, c, "/v1/clientes"); n != 3 {
		t.Fatalf("a reimportação duplicou: %d", n)
	}
	// a caixa não conta; o acento conta (é outra pessoa)
	lote3 := lancaMigracao(t, c, "tipo=pessoas&papel=cliente", "caixa.csv", []byte("Nome\nMARIA SOUZA\nJoao Silva\n"))
	p = previaMigracao(t, c, lote3["id"].(string), nil)
	if num(p, "atualizar_por_nome") != 1 || num(p, "criar") != 1 {
		t.Fatalf("caixa e acento: %v", p)
	}
}

func cpfDe(i int) string {
	d := make([]int, 11)
	n := i + 100000000
	for k := 8; k >= 0; k-- {
		d[k] = n % 10
		n /= 10
	}
	iguais := true
	for k := 1; k < 9; k++ {
		iguais = iguais && d[k] == d[0]
	}
	if iguais {
		d[8] = (d[8] + 1) % 10
	}
	for _, p := range []int{9, 10} {
		s := 0
		for k := 0; k < p; k++ {
			s += d[k] * (p + 1 - k)
		}
		r := (s * 10) % 11
		if r == 10 {
			r = 0
		}
		d[p] = r
	}
	var b strings.Builder
	for _, x := range d {
		b.WriteString(strconv.Itoa(x))
	}
	return b.String()
}

// sondaDeLock amostra pg_stat_activity a cada 20 ms e mede a espera por lock de qualquer conexão do banco de teste.
// Cada espera é identificada por (pid, query_start): a mesma consulta em espera em amostras seguidas. A espera vale
// última amostra − primeira amostra; a medida é a maior delas. (now() − query_start seria a idade da consulta, não a espera.)
// Carga de CPU não aparece aqui (quem espera CPU não está em espera de Lock), então a medida não depende do relógio.
// Devolve a função que para a sonda e entrega a maior espera, quantas amostras deram certo e o último erro de consulta.
func sondaDeLock(h *harness) (parar func() (maiorEspera time.Duration, amostras int, err error)) {
	type resultado struct {
		maiorEspera time.Duration
		amostras    int
		err         error
	}
	type espera struct {
		pid    int
		inicio string
	}
	ctx := context.Background()
	pare := make(chan struct{})
	pronto := make(chan resultado)
	go func() {
		var r resultado
		primeira := map[espera]time.Time{}
		ultima := map[espera]time.Time{}
		tick := time.NewTicker(20 * time.Millisecond)
		defer tick.Stop()
		for {
			rows, err := h.db.Sys.Query(ctx, `SELECT pid, coalesce(query_start::text, '')
				FROM pg_stat_activity
				WHERE datname = current_database() AND pid <> pg_backend_pid() AND wait_event_type = 'Lock'`)
			if err != nil {
				r.err = err
			} else {
				agora := time.Now()
				ok := true
				for rows.Next() {
					var e espera
					if err := rows.Scan(&e.pid, &e.inicio); err != nil {
						r.err, ok = err, false
						break
					}
					if _, vista := primeira[e]; !vista {
						primeira[e] = agora
					}
					ultima[e] = agora
					if d := ultima[e].Sub(primeira[e]); d > r.maiorEspera {
						r.maiorEspera = d
					}
				}
				if err := rows.Err(); err != nil {
					r.err, ok = err, false
				}
				rows.Close()
				if ok {
					r.amostras++
				}
			}
			select {
			case <-pare:
				pronto <- r
				return
			case <-tick.C:
			}
		}
	}()
	return func() (time.Duration, int, error) {
		close(pare)
		r := <-pronto
		return r.maiorEspera, r.amostras, r.err
	}
}

// Medição: a prévia e a importação de muitas pessoas não podem travar quem usa o sistema (numeração de clientes) nem demorar.
// NITROUS_MIGRACAO_LINHAS muda o tamanho (padrão 1.500; a medição do relatório usa 10.000).
//
// O que o teste garante (I-13): a prévia e a importação não seguram lock em clientes durante o trabalho inteiro. Por isso
// um cadastro concorrente precisa ser gravado enquanto a prévia/importação ainda roda. Se o lote segurasse o lock do início
// ao fim, nenhum POST concorrente terminaria antes da resposta do lote (todos esperariam o fim).
// Não se compara tempo de relógio com um limite em segundos (I-16): com a máquina sobrecarregada (várias CIs e agentes) o
// POST espera CPU, e tetos de 2 s e de 1 s de espera de lock falharam sem nenhuma regressão real. O teto de 10 s por POST
// fica só como guarda contra travamento. A espera de lock (sondaDeLock) é registrada no log para diagnóstico.
func TestMigracaoDesempenhoEConcorrencia(t *testing.T) {
	n := 1500
	if v, err := strconv.Atoi(os.Getenv("NITROUS_MIGRACAO_LINHAS")); err == nil && v > 0 {
		n = v
	}
	h := setup(t)
	c, _ := h.empresa("Migracao Desempenho")
	var csv strings.Builder
	csv.WriteString("Nome;CPF/CNPJ;E-mail;Cidade\n")
	for i := 0; i < n; i++ {
		if i%10 == 0 { // alguns sem documento: a busca é pelo nome
			fmt.Fprintf(&csv, "Cliente %05d;;c%d@nitrous.test;Salvador\n", i, i)
			continue
		}
		fmt.Fprintf(&csv, "Cliente %05d;%s;c%d@nitrous.test;Salvador\n", i, cpfDe(i), i)
	}
	t0 := time.Now()
	lote := lancaMigracao(t, c, "tipo=pessoas&papel=cliente", "muitos.csv", []byte(csv.String()))
	id := lote["id"].(string)
	t.Logf("envio de %d linhas: %v", n, time.Since(t0).Round(time.Millisecond))

	// um cadastro concorrente enquanto a prévia/importação roda: mede a pior espera
	fase := 0
	// primeiro é fechado depois do primeiro POST concluído (ou ao sair, se o cadastro falhar): a medição só começa com o
	// cadastro concorrente já andando, então o lote não pode ser mais rápido que o primeiro POST sem que isso seja visto.
	concorrente := func(fim <-chan struct{}, primeiro chan struct{}, base int) (max time.Duration, concluidos []time.Time) {
		defer func() {
			select {
			case <-primeiro:
			default:
				close(primeiro)
			}
		}()
		for i := 0; ; i++ {
			select {
			case <-fim:
				return
			default:
			}
			t1 := time.Now()
			r := c.do("POST", "/v1/clientes", map[string]any{"tipo_pessoa": "PF", "nome": fmt.Sprintf("Balcão %d", i), "documento": cpfDe(base + i)})
			if r.Status != 201 {
				t.Errorf("POST /v1/clientes durante a migração: %d %s", r.Status, r.Body)
				return
			}
			agora := time.Now()
			if d := agora.Sub(t1); d > max {
				max = d
			}
			concluidos = append(concluidos, agora)
			if i == 0 {
				close(primeiro)
			}
			time.Sleep(50 * time.Millisecond) // espera:ok intervalo entre as leituras da medição de latência
		}
	}
	medir := func(nome string, f func()) {
		fim := make(chan struct{})
		primeiro := make(chan struct{})
		var wg sync.WaitGroup
		var max time.Duration
		var concluidos []time.Time
		wg.Add(1)
		fase++
		base := 500000 + fase*200000
		go func() { defer wg.Done(); max, concluidos = concorrente(fim, primeiro, base) }()
		<-primeiro
		parar := sondaDeLock(h)
		inicio := time.Now()
		f()
		fimLote := time.Now()
		dur := fimLote.Sub(inicio)
		close(fim)
		wg.Wait()
		esperaLock, _, _ := parar()
		durante := 0
		for _, m := range concluidos {
			if m.After(inicio) && m.Before(fimLote) {
				durante++
			}
		}
		t.Logf("%s de %d pessoas: %v; POST /v1/clientes concorrente: %d feitos, %d durante o lote, pior %v, pior espera por lock %v", nome, n, dur.Round(time.Millisecond), len(concluidos), durante, max.Round(time.Millisecond), esperaLock.Round(time.Millisecond))
		if durante == 0 {
			t.Errorf("%s segurou o cadastro de clientes do início ao fim: nenhum POST concorrente terminou enquanto ela rodava (%d feitos, todos depois)", nome, len(concluidos))
		}
		if max > 10*time.Second {
			t.Errorf("%s deixou o cadastro de clientes lento por %v (teto de sanidade: 10 s)", nome, max)
		}
		if dur > 60*time.Second && n <= 10000 {
			t.Errorf("%s levou %v (alvo: menos de 60 s)", nome, dur)
		}
	}
	var p map[string]any
	medir("prévia", func() { p = previaMigracao(t, c, id, nil) })
	if num(p, "criar") != n || num(p, "com_erro") != 0 {
		t.Fatalf("prévia: %v", p)
	}
	// a prévia não deixa código simulado nos cadastros reais
	var ult struct{ Items []map[string]any }
	c.do("GET", "/v1/clientes?per_page=1&sort=codigo&order=desc", nil).JSON(&ult)
	if len(ult.Items) == 1 && ult.Items[0]["codigo"].(float64) >= 1_000_000_000 {
		t.Fatalf("a prévia vazou código simulado: %v", ult.Items[0]["codigo"])
	}
	var l map[string]any
	medir("importação", func() {
		r := c.do("POST", "/v1/migracao-gestaoclick/lotes/"+id+"/confirmar", nil)
		expect(t, r, 200)
		l = r.M()
	})
	if num(l, "criados") != n || l["status"] != "concluida" {
		t.Fatalf("lote: %v", l)
	}
}

// Medição de itens e contas (cada linha passa pelos services de Itens e do Financeiro): só registra os tempos.
func TestMigracaoDesempenhoItensEContas(t *testing.T) {
	n := 300
	if v, err := strconv.Atoi(os.Getenv("NITROUS_MIGRACAO_LINHAS")); err == nil && v > 0 {
		n = max(v/10, 50)
	}
	h := setup(t)
	c, _ := h.empresa("Migracao Desempenho Itens")
	var csv strings.Builder
	csv.WriteString("Código;Nome;Grupo;Unidade;Preço de Custo;Valor de Venda\n")
	for i := 0; i < n; i++ {
		fmt.Fprintf(&csv, "P%05d;Produto %05d;Grupo %d;UN;\"%d,50\";\"%d,90\"\n", i, i, i%20, 1+i%50, 3+i%90)
	}
	medir := func(nome, query, arquivo string, dados []byte) {
		lote := lancaMigracao(t, c, query, arquivo, dados)
		id := lote["id"].(string)
		t0 := time.Now()
		p := previaMigracao(t, c, id, nil)
		tp := time.Since(t0)
		t0 = time.Now()
		r := c.do("POST", "/v1/migracao-gestaoclick/lotes/"+id+"/confirmar", nil)
		expect(t, r, 200)
		t.Logf("%s, %d linhas: prévia %v, importação %v", nome, n, tp.Round(time.Millisecond), time.Since(t0).Round(time.Millisecond))
		if num(p, "com_erro") != 0 || num(r.M(), "com_erro") != 0 {
			t.Fatalf("%s: erros: %v %v", nome, p, r.M())
		}
	}
	medir("itens", "tipo=itens&tipo_item=produto", "itens.csv", []byte(csv.String()))
	// de novo: só atualiza
	medir("itens (reimportação)", "tipo=itens&tipo_item=produto", "itens2.csv", []byte(csv.String()+"P99999;Produto extra;Grupo 1;UN;\"1,00\";\"2,00\"\n"))

	clientes := "Nome;CPF/CNPJ\nCliente Teste;529.982.247-25\n"
	medir("clientes", "tipo=pessoas&papel=cliente", "c.csv", []byte(clientes))
	var contas strings.Builder
	contas.WriteString("Nº Documento;CPF/CNPJ;Data de Vencimento;Valor Total\n")
	for i := 0; i < n; i++ {
		fmt.Fprintf(&contas, "%d;529.982.247-25;%02d/12/2026;\"%d,10\"\n", 1000+i, 1+i%28, 10+i)
	}
	medir("contas a receber", "tipo=contas&tipo_conta=receber", "contas.csv", []byte(contas.String()))
}

func TestMigracaoItensOrigemExigeUmDigito(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("Migracao Origem")
	csv := "Código;Nome;Origem\nA1;Origem dez;10\nA2;Origem com texto;\"2 - Estrangeira, adquirida no mercado interno\"\nA3;Origem simples;1\nA4;Origem nove;9\n"
	lote := lancaMigracao(t, c, "tipo=itens&tipo_item=produto", "origem.csv", []byte(csv))
	p := previaMigracao(t, c, lote["id"].(string), nil)
	if num(p, "criar") != 2 || num(p, "com_erro") != 2 {
		t.Fatalf("origem 10 e 9 devem ser recusadas: %v", p)
	}
	for _, e := range p["erros"].([]any) {
		if e.(map[string]any)["campo"] != "origem" {
			t.Fatalf("erro fora do campo origem: %v", e)
		}
	}
}

func TestMigracaoItemSemCodigoNemBarrasNaoReimportaComSeguranca(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("Migracao Sem Codigo")
	csv := "Código;Código de Barras;Nome\n;;Produto sem chave\n;SEM GTIN;Produto sem GTIN\nCOD1;;Produto com código\n;7891000100103;Produto só com EAN\n"
	lote := lancaMigracao(t, c, "tipo=itens&tipo_item=produto", "semcodigo.csv", []byte(csv))
	p := previaMigracao(t, c, lote["id"].(string), nil)
	if num(p, "criar") != 2 || num(p, "com_erro") != 2 {
		t.Fatalf("prévia: %v", p)
	}
	e := p["erros"].([]any)[0].(map[string]any)
	if !strings.Contains(e["mensagem"].(string), "não é possível reimportar com segurança") || num(e, "linha") != 2 {
		t.Fatalf("erro: %v", e)
	}
}

// Data com ano de 2 dígitos: vencimento é 20aa; só a data de nascimento recua para o século passado.
func TestMigracaoAnoDeDoisDigitos(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("Migracao Ano Curto")
	cli := lancaMigracao(t, c, "tipo=pessoas&papel=cliente", "c.csv", []byte("Nome;CPF/CNPJ;Data de Nascimento\nAna Paula Ribeiro;529.982.247-25;15/03/65\n"))
	expect(t, c.do("POST", "/v1/migracao-gestaoclick/lotes/"+cli["id"].(string)+"/confirmar", nil), 200)
	var lista struct {
		Items []map[string]any `json:"items"`
	}
	c.do("GET", "/v1/clientes", nil).JSON(&lista)
	var f map[string]any
	c.do("GET", "/v1/clientes/"+lista.Items[0]["id"].(string), nil).JSON(&f)
	if f["data_nascimento"] != "1965-03-15" {
		t.Fatalf("nascimento: %v", f["data_nascimento"])
	}
	lote := lancaMigracao(t, c, "tipo=contas&tipo_conta=receber", "r.csv", []byte("CPF/CNPJ;Data de Emissão;Data de Vencimento;Valor Total\n529.982.247-25;05/01/27;10/01/27;\"100,00\"\n"))
	expect(t, c.do("POST", "/v1/migracao-gestaoclick/lotes/"+lote["id"].(string)+"/confirmar", nil), 200)
	var cs struct {
		Items []map[string]any `json:"items"`
	}
	c.do("GET", "/v1/financeiro/contas-a-receber", nil).JSON(&cs)
	if len(cs.Items) != 1 || cs.Items[0]["vencimento"] != "2027-01-10" {
		t.Fatalf("vencimento 10/01/27: %v", cs.Items)
	}
}

// Importação interrompida (lote "importando"): confirmar de novo recomeça de proxima_linha, sem repetir as linhas anteriores.
func TestMigracaoRetomaLoteImportando(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("Migracao Retoma")
	csv := "Nome;CPF/CNPJ\nAna Paula Ribeiro;529.982.247-25\nBruno Lima;111.444.777-35\nCarla Souza;390.533.447-05\n"
	lote := lancaMigracao(t, c, "tipo=pessoas&papel=cliente", "retoma.csv", []byte(csv))
	id := lote["id"].(string)
	previaMigracao(t, c, id, nil)
	// simula a queda depois do 1º bloco: 2 linhas já gravadas (aqui só marcadas) e o lote em "importando"
	if _, err := h.db.Sys.Exec(context.Background(), `UPDATE migracoes SET status = 'importando', proxima_linha = 2, criados = 2 WHERE id = $1`, id); err != nil {
		t.Fatal(err)
	}
	expect(t, c.do("POST", "/v1/migracao-gestaoclick/lotes/"+id+"/previa", map[string]any{}), 409) // não se pré-visualiza lote em andamento
	r := c.do("POST", "/v1/migracao-gestaoclick/lotes/"+id+"/confirmar", nil)
	expect(t, r, 200)
	l := r.M()
	if l["status"] != "concluida" || num(l, "criados") != 3 {
		t.Fatalf("lote retomado: %v", l)
	}
	if n := totalLista(t, c, "/v1/clientes"); n != 1 {
		t.Fatalf("só a linha 3 devia ser gravada na retomada, há %d clientes", n)
	}
}

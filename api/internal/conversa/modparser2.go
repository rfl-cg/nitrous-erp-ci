package conversa

import (
	"strconv"
	"strings"
	"time"

	"github.com/shopspring/decimal"

	"nitrous/api/internal/platform/br"
	"nitrous/api/internal/platform/num"
	"nitrous/api/internal/platform/texto"
)

// ---------- financeiro: baixar ----------

var verbosBaixar = conjunto("baixa", "baixar", "baixe", "quita", "quitar", "quite", "liquida", "liquidar")
var palavrasConta = conjunto("conta", "contas", "titulo", "boleto", "duplicata", "fatura", "lancamento")
var fillersBaixa = conjunto("a", "o", "as", "os", "conta", "contas", "titulo", "boleto", "duplicata", "fatura", "lancamento", "da", "do", "de", "dos", "das", "para", "pro", "pra", "pagar", "receber", "numero", "n", "com", "no", "na")

func parseBaixar(f frase, agora time.Time) *CmdModulo {
	n := f.n
	c := &CmdModulo{Modulo: ModFinanceiro, Acao: "baixar"}
	ini := 0
	switch {
	case n[0] == "paguei" || n[0] == "pagamos" || n[0] == "pago":
		c.Tipo, ini = "pagar", 1
	case n[0] == "recebi" || n[0] == "recebemos":
		c.Tipo, ini = "receber", 1
	case verbosBaixar[n[0]] || (n[0] == "da" && len(n) > 1 && n[1] == "baixa") || (n[0] == "dar" && len(n) > 1 && n[1] == "baixa"):
		tem := false
		for _, w := range n {
			if palavrasConta[w] {
				tem = true
			}
		}
		if !tem {
			return nil
		}
		ini = 1
		if n[0] == "da" || n[0] == "dar" {
			ini = 2
		}
	case (n[0] == "paga" || n[0] == "pagar") && indice(n, 1, "conta", "contas", "boleto", "titulo") > 0:
		c.Tipo, ini = "pagar", 1
	case n[0] == "recebe" || n[0] == "receber":
		if indice(n, 1, "conta", "contas", "titulo", "boleto") < 0 {
			return nil
		}
		c.Tipo, ini = "receber", 1
	default:
		return nil
	}
	for i := ini; i+1 < len(n); i++ {
		if n[i] == "a" && (n[i+1] == "pagar" || n[i+1] == "receber") {
			c.Tipo = n[i+1]
		}
	}
	usados := map[int]bool{}
	// o termo é o que sobra depois dos conectivos: nome da pessoa, parte da descrição ou o número da conta
	i := ini
	for i < len(n) && fillersBaixa[n[i]] {
		i++
	}
	if i < len(n) && ehNumeroTok(n[i]) && !strings.ContainsAny(n[i], ",.") && (i+1 == len(n) || n[i+1] == "hoje") {
		if v, err := strconv.ParseInt(n[i], 10, 64); err == nil {
			c.Numero = v
			return c
		}
	}
	nome, _ := nomeAte(f, i, conjunto("hoje", "ontem", "dia", "valor", "parcial", "ate", "por", "r", "reais", "real"), usados)
	c.Termo = nome
	return c
}

// ---------- estoque ----------

var unidadesGenericas = conjunto("un", "und", "unid", "unidade", "unidades", "pc", "pcs", "peca", "pecas")
var unidadesConhecidas = conjunto("un", "und", "unid", "unidade", "unidades", "pc", "pcs", "peca", "pecas", "caixa", "caixas", "cx", "kg", "g", "l", "lt", "litro", "litros", "pacote", "pacotes", "pct", "fardo", "fardos", "saco", "sacos", "m", "metro", "metros", "duzia", "duzias")

// lerQtdUnidade lê «10», «dez caixas de», «2,5 kg de» em n[i:]; devolve quantidade, unidade (como falada) e onde parou.
func lerQtdUnidade(n []string, i int) (string, string, int) {
	for i < len(n) && (n[i] == "de" || n[i] == "do" || n[i] == "da" || n[i] == "no" || n[i] == "o" || n[i] == "a" || n[i] == "as" || n[i] == "os") {
		i++
	}
	q, k := numeroTokens(n, i)
	if k == 0 {
		return "", "", i
	}
	i += k
	un := ""
	if i < len(n) && unidadesConhecidas[n[i]] {
		un = n[i]
		i++
	}
	if i < len(n) && (n[i] == "de" || n[i] == "do" || n[i] == "da") {
		i++
	}
	return q, un, i
}

var fimTermoProduto = conjunto("no", "na", "nos", "nas", "para", "pra", "pro", "ao", "aos", "do", "da", "dos", "das", "com", "fornecedor", "fornecedores", "loja", "filial", "por", "a", "em", "cada", "custo", "preco")

func termoProduto(f frase, de int, extra conj) (string, int) {
	n := f.n
	i := de
	for i < len(n) {
		if fimTermoProduto[n[i]] && i > de && (n[i] != "de") && (n[i] != "do" && n[i] != "da" || i+1 < len(n) && (n[i+1] == "loja" || n[i+1] == "filial" || n[i+1] == "estoque" || n[i+1] == "fornecedor")) {
			break
		}
		if extra[n[i]] && i > de {
			break
		}
		i++
	}
	return f.texto(de, i, nil), i
}

func parseEstoque(f frase, agora time.Time) *CmdModulo {
	n := f.n
	iEst := indice(n, 0, "estoque")
	// saldo: «saldo de X», «estoque de X», «como está o estoque de X»
	if (n[0] == "saldo" || n[0] == "estoque" || n[0] == "posicao" || (n[0] == "como" && iEst > 0)) && len(n) > 1 {
		ini := 1
		if n[0] == "como" {
			ini = iEst + 1
		}
		for ini < len(n) && conjunto("de", "do", "da", "o", "a", "esta", "ta", "estoque", "saldo", "no").tem(n[ini]) {
			ini++
		}
		if ini < len(n) {
			return &CmdModulo{Modulo: ModEstoque, Acao: "saldo", Termo: f.texto(ini, len(n), nil)}
		}
		return nil
	}
	if iEst < 0 && !(indice(n, 0, "entrada", "saida") >= 0) {
		return nil
	}
	// ajustar o saldo para um valor
	if conjunto("ajusta", "ajustar", "ajuste", "acerta", "acertar", "corrige", "corrigir", "atualiza", "atualizar", "define", "deixa", "deixar").tem(n[0]) && iEst >= 0 {
		iPara := indice(n, iEst+1, "para", "pra", "em", "com")
		if iPara < 0 {
			return nil
		}
		ini := iEst + 1
		for ini < iPara && conjunto("de", "do", "da", "o", "a", "dos", "das").tem(n[ini]) {
			ini++
		}
		q, un, _ := lerQtdUnidade(n, iPara+1)
		if q == "" || ini >= iPara {
			return nil
		}
		return &CmdModulo{Modulo: ModEstoque, Acao: "ajustar", Termo: f.texto(ini, iPara, nil), Quantidade: q, Unidade: un}
	}
	// entrada e saída
	iEntrada := indice(n, 0, "entrada", "acrescenta", "acrescentar", "soma", "somar", "adiciona", "adicionar", "poe", "colocar", "coloca")
	iSaida := indice(n, 0, "saida", "retira", "retirar", "tira", "tirar", "remove", "remover", "diminui", "diminuir", "baixa", "baixar")
	acao, v := "", -1
	switch {
	case iEntrada >= 0 && iEntrada <= 2 && (n[iEntrada] == "entrada" || iEst >= 0):
		acao, v = "entrada", iEntrada
	case iSaida >= 0 && iSaida <= 2 && (n[iSaida] == "saida" || iEst >= 0):
		acao, v = "saida", iSaida
	default:
		return nil
	}
	ini := v + 1
	if n[v] == "entrada" || n[v] == "saida" {
		for ini < len(n) && conjunto("de", "do", "da", "no", "na", "estoque", "no").tem(n[ini]) {
			ini++
		}
	}
	q, un, p := lerQtdUnidade(n, ini)
	if q == "" {
		return nil
	}
	termo, _ := termoProduto(f, p, conjunto("estoque"))
	termo = strings.TrimSpace(termo)
	if termo == "" {
		return nil
	}
	return &CmdModulo{Modulo: ModEstoque, Acao: acao, Termo: termo, Quantidade: q, Unidade: un}
}

// lojaNome corta o nome da loja depois de «loja»/«filial» (ou o que vier) até o fim ou a próxima preposição de destino.
func lojaNome(f frase, de, ate int) string {
	n := f.n
	for de < ate && conjunto("a", "o", "na", "no", "loja", "filial", "da", "do", "de").tem(n[de]) {
		de++
	}
	return f.texto(de, ate, nil)
}

func parseTransferir(f frase, agora time.Time) *CmdModulo {
	n := f.n
	gatilho := conjunto("transfere", "transferir", "transfira", "transferencia", "transfer")
	manda := conjunto("manda", "mande", "passa", "passe", "envia", "envie", "leva")
	switch {
	case gatilho[n[0]]:
	case manda[n[0]] && (indice(n, 1, "loja", "filial") > 0):
	case n[0] == "faz" && len(n) > 2 && n[1] == "transferencia":
	default:
		return nil
	}
	iPara := -1
	for i := 1; i < len(n); i++ {
		if (n[i] == "para" || n[i] == "pra") && i+1 < len(n) {
			iPara = i
		}
	}
	if iPara < 0 {
		return nil
	}
	iOrigem := -1
	for i := 1; i < iPara; i++ {
		if (n[i] == "da" || n[i] == "do" || n[i] == "de") && i+1 < iPara && (n[i+1] == "loja" || n[i+1] == "filial") {
			iOrigem = i
		}
	}
	ini := 1
	if n[0] == "faz" {
		ini = 2
	}
	q, un, p := lerQtdUnidade(n, ini)
	if q == "" {
		return nil
	}
	fimProd := iPara
	if iOrigem >= 0 {
		fimProd = iOrigem
	}
	if p >= fimProd {
		return nil
	}
	c := &CmdModulo{Modulo: ModEstoque, Acao: "transferir", Quantidade: q, Unidade: un, Termo: f.texto(p, fimProd, nil), Destino: lojaNome(f, iPara+1, len(n))}
	if iOrigem >= 0 {
		c.Origem = lojaNome(f, iOrigem+1, iPara)
	}
	return c
}

// ---------- compras ----------

var fimFornecedor = conjunto("a", "por", "custo", "cada", "r", "valor", "preco", "reais", "real", "ate", "para", "no", "na", "em")

func parseCompras(f frase, agora time.Time) *CmdModulo {
	n := f.n
	iCot := indice(n, 0, "cotacao", "cotar", "cota")
	if iCot >= 0 && iCot <= 3 && (iCot == 0 || verbosCriar[n[0]] || conjunto("quero", "preciso", "pede", "pedir", "abre", "abrir", "faz", "fazer", "uma", "nova", "novo").tem(n[0])) {
		c := &CmdModulo{Modulo: ModCompras, Acao: "cotacao"}
		ini := iCot + 1
		q, un, p := lerQtdUnidade(n, ini)
		if q == "" {
			q, un, p = "1", "", ini
			for p < len(n) && conjunto("de", "do", "da", "para", "o", "a").tem(n[p]) {
				p++
			}
		}
		termo, fim := termoProduto(f, p, conjunto())
		c.Quantidade, c.Unidade, c.Termo = q, un, termo
		if c.Termo == "" {
			return nil
		}
		if iF := indice(n, fim, "com", "fornecedor", "fornecedores", "para", "aos", "ao"); iF >= 0 {
			j := iF + 1
			for j < len(n) && conjunto("fornecedor", "fornecedores", "o", "os", "a", "as", "do", "da", "dos", "das", "com").tem(n[j]) {
				j++
			}
			var atual []int
			flush := func() {
				if len(atual) > 0 {
					c.Fornecedores = append(c.Fornecedores, f.texto(atual[0], atual[len(atual)-1]+1, nil))
					atual = nil
				}
			}
			for k := j; k < len(n); k++ {
				if n[k] == "e" || n[k] == "ou" {
					flush()
					continue
				}
				atual = append(atual, k)
			}
			flush()
		}
		return c
	}
	iPed := -1
	switch {
	case (n[0] == "comprar" || n[0] == "compre" || n[0] == "compra") && len(n) > 2:
		iPed = 0
	case indice(n, 0, "pedido", "ordem") >= 0 && indice(n, 0, "compra") > indice(n, 0, "pedido", "ordem"):
		iPed = indice(n, 0, "compra")
	case verbosCriar[n[0]] && len(n) > 2 && n[1] == "compra":
		iPed = 1
	}
	if iPed < 0 {
		return nil
	}
	c := &CmdModulo{Modulo: ModCompras, Acao: "pedido"}
	q, un, p := lerQtdUnidade(n, iPed+1)
	if q == "" {
		return nil
	}
	iF := indice(n, p, "fornecedor", "fornecedora")
	fimProd := len(n)
	if iF >= 0 {
		fimProd = iF
	} else {
		for i := p + 1; i < len(n); i++ {
			if n[i] == "do" || n[i] == "da" || n[i] == "com" {
				iF, fimProd = i, i
			}
		}
	}
	if iF < 0 {
		return nil
	}
	for fimProd > p && conjunto("do", "da", "com", "de", "no", "na", "ao", "para", "pra").tem(n[fimProd-1]) {
		fimProd--
	}
	c.Quantidade, c.Unidade, c.Termo = q, un, f.texto(p, fimProd, nil)
	usados := map[int]bool{}
	j := iF + 1
	for j < len(n) && conjunto("o", "a", "do", "da", "de", "fornecedor", "fornecedora").tem(n[j]) {
		j++
	}
	fim := j
	for fim < len(n) && !fimFornecedor[n[fim]] && !ehNumeroTok(n[fim]) {
		fim++
	}
	c.Pessoa = f.texto(j, fim, nil)
	if c.Termo == "" || c.Pessoa == "" {
		return nil
	}
	if v, ok := lerValor(n, fim, len(n), usados); ok {
		c.Preco = v
	}
	return c
}

// ---------- agenda ----------

func parseAgenda(f frase, agora time.Time) *CmdModulo {
	n := f.n
	acao, g := "", -1
	switch {
	case n[0] == "me" && len(n) > 2 && (n[1] == "lembra" || n[1] == "lembre" || n[1] == "avisa" || n[1] == "avise"):
		acao, g = "lembrete", 1
	case n[0] == "lembrete" || n[0] == "lembra" || n[0] == "lembre" || n[0] == "lembrar":
		acao, g = "lembrete", 0
	case n[0] == "tarefa":
		acao, g = "tarefa", 0
	case n[0] == "compromisso" || n[0] == "reuniao" || n[0] == "evento" || n[0] == "visita":
		acao, g = "compromisso", 0
	case (n[0] == "marca" || n[0] == "marcar" || n[0] == "marque" || n[0] == "agenda" || n[0] == "agendar" || n[0] == "agende") && len(n) > 2:
		if n[0] == "agenda" && (n[1] == "de" || n[1] == "do" || n[1] == "da") {
			return nil // «agenda de hoje» é consulta, não compromisso
		}
		acao, g = "compromisso", 0
	case (verbosCriar[n[0]] || n[0] == "quero" || n[0] == "preciso") && len(n) > 2:
		for i := 1; i < len(n) && i < 4; i++ {
			switch n[i] {
			case "compromisso", "reuniao", "evento", "visita":
				acao, g = "compromisso", i
			case "lembrete":
				acao, g = "lembrete", i
			case "tarefa":
				acao, g = "tarefa", i
			}
			if g >= 0 {
				break
			}
		}
	}
	if acao == "" || g < 0 || len(n) <= g+1 {
		return nil
	}
	usados := map[int]bool{}
	for i := 0; i <= g; i++ {
		usados[i] = true
	}
	// «reunião com João» e «visita ao cliente» guardam a palavra do gatilho no título
	if n[g] == "reuniao" || n[g] == "visita" || n[g] == "evento" {
		delete(usados, g)
	}
	q, dq := lerQuando(n, g+1, agora)
	for k := range dq {
		usados[k] = true
	}
	var fim *time.Time
	// duração: «por 2 horas», «por 30 minutos»
	for i := g + 1; i+2 < len(n); i++ {
		if n[i] == "por" && ehNumeroTok(n[i+1]) && (ehHoraUnidade(n[i+2]) || n[i+2] == "minutos" || n[i+2] == "min" || n[i+2] == "minuto") {
			v, _ := num.Texto(numeroDecimal(n[i+1]))
			ini, _, ok := q.resolver(agora)
			if ok && q.temHora && v.IsPositive() {
				d := time.Duration(v.Mul(decimal.NewFromInt(int64(time.Hour))).IntPart())
				if !ehHoraUnidade(n[i+2]) {
					d = time.Duration(v.Mul(decimal.NewFromInt(int64(time.Minute))).IntPart())
				}
				x := ini.Add(d)
				fim = &x
			}
			usados[i], usados[i+1], usados[i+2] = true, true, true
		}
	}
	titulo := f.texto(g+1, len(n), usados)
	for _, w := range []string{"de ", "que ", "para ", "pra ", "um ", "uma ", "o ", "a ", "do ", "da "} {
		for strings.HasPrefix(strings.ToLower(titulo), w) {
			titulo = titulo[len(w):]
		}
	}
	titulo = strings.TrimSpace(strings.TrimRight(titulo, " ,.-"))
	for _, w := range []string{" as", " às", " em", " no", " na", " para", " de", " a"} {
		titulo = strings.TrimSuffix(titulo, w)
	}
	if (n[g] == "reuniao" || n[g] == "visita" || n[g] == "evento") && !strings.EqualFold(strings.Fields(titulo + " x")[0], f.o[g]) {
		titulo = f.o[g] + " " + titulo
	}
	titulo = texto.Capitalizar(strings.TrimSpace(titulo))
	if titulo == "" {
		return nil
	}
	c := &CmdModulo{Modulo: ModAgenda, Acao: acao, Titulo: titulo}
	if d, dia, ok := q.resolver(agora); ok {
		if dia {
			c.Inicio, c.DiaTodo = d.Format("2006-01-02"), true
		} else {
			c.Inicio = d.Format(time.RFC3339)
		}
	} else {
		c.SemQuando = true
	}
	if fim != nil {
		c.Fim = fim.In(br.Fuso).Format(time.RFC3339)
	}
	return c
}

// Package contrato é a suíte de contrato dos conectores de canal de venda: o mesmo conjunto de testes roda contra o
// conector falso e, quando existirem, contra o do Mercado Livre e o da Shopee (cada um diante do seu servidor falso, com as
// respostas gravadas do canal). Um conector só entra no sistema com a suíte verde.
//
// Quem implementa um conector escreve um teste que chama Suite com uma função que sobe o servidor falso do canal e devolve o
// conector mais um Mundo (como dirigir esse servidor falso).
package contrato

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/shopspring/decimal"

	"nitrous/api/internal/canais/conector"
)

// Mundo é o servidor falso do canal visto pela suíte: cada canal o implementa com as respostas e o formato dele.
type Mundo interface {
	Codigo() string                                                   // código de autorização aceito
	CodigoInvalido() string                                           // código que o canal recusa
	Vendedor() conector.ContaExterna                                  // quem o código aceito identifica (ID e Tipo)
	SemearAnuncios([]conector.Anuncio)                                // o canal passa a ter exatamente estes anúncios
	SemearPedidos([]conector.PedidoCanal)                             // idem, pedidos
	Anuncio(id string) (conector.Anuncio, bool)                       // como o canal vê o anúncio agora
	ChaveDaNota(pedidoExtID string) string                            // chave de NF-e que o canal guardou para o pedido ("" se nenhuma)
	LimitarProximas(n int, espera time.Duration)                      // as n próximas chamadas recebem o limite de chamadas
	LimitarProximasCom(n int, retryAfter string)                      // idem, com este valor bruto no Retry-After
	FalharProximas(n int)                                             // as n próximas chamadas recebem erro do servidor (5xx)
	RecusarProxima(motivo string)                                     // a próxima atualização é recusada por regra de negócio
	RevogarTokens()                                                   // o vendedor revogou o aplicativo
	Aviso(extConta, topico, recurso, id string) ([]byte, http.Header) // um aviso do canal, com a assinatura que ele usa
	AvisoAdulterado() ([]byte, http.Header)                           // um aviso cuja assinatura/formato não confere
	Fechar()
}

// MundoComReset é o Mundo de um canal que diz a espera do limite num cabeçalho de reset em milissegundos (a Nuvemshop, com o
// X-Rate-Limit-Reset). É opcional: a suíte só roda o caso do reset para quem o implementa.
type MundoComReset interface {
	LimitarProximasComReset(n int, resetMs string) // as n próximas chamadas recebem o limite com este valor bruto no reset
}

// RefreshFixo é implementado pelo Mundo de canal cujo refresh token NÃO gira (Amazon LWA: o mesmo refresh token vale até o vendedor
// revogar). A suíte então confere que a renovação traz acesso novo e que o refresh continua valendo, em vez de exigir a troca.
type RefreshFixo interface{ RefreshFixo() bool }

// SemAvisos é implementado pelo Mundo de canal que ainda não recebe avisos (Amazon, nesta etapa só consulta por intervalo): a suíte
// confere que todo aviso é recusado em vez de exigir que o válido passe.
type SemAvisos interface{ SemAvisos() bool }

// SKUEhOID é implementado pelo Mundo de canal em que a chave do anúncio É o SKU do vendedor (Amazon): o SKU que o conector devolve é o
// próprio ExtID, e não o código de referência semeado.
type SKUEhOID interface{ SKUEhOID() bool }

// Fabrica sobe um servidor falso novo e o conector ligado a ele.
type Fabrica func(t *testing.T) (conector.Conector, Mundo)

func decimais(s string) decimal.Decimal { return decimal.RequireFromString(s) }

// Suite roda todos os casos do contrato.
func Suite(t *testing.T, nova Fabrica) {
	t.Helper()
	caso := func(nome string, f func(t *testing.T, c conector.Conector, m Mundo)) {
		t.Run(nome, func(t *testing.T) {
			c, m := nova(t)
			t.Cleanup(m.Fechar)
			f(t, c, m)
		})
	}
	ctx := context.Background()
	conectar := func(t *testing.T, c conector.Conector, m Mundo) (conector.Credencial, conector.ContaExterna) {
		t.Helper()
		cred, conta, err := c.TrocarCodigo(ctx, m.Codigo(), "https://app.nitrous.test/retorno")
		if err != nil {
			t.Fatalf("TrocarCodigo: %v", err)
		}
		return cred, conta
	}
	semAcento := func(t *testing.T, err error, cred conector.Credencial) {
		t.Helper()
		if err == nil {
			return
		}
		for _, segredo := range []string{cred.Acesso, cred.Renovacao} {
			if segredo != "" && strings.Contains(err.Error(), segredo) {
				t.Fatalf("o erro vazou um token: %v", err)
			}
		}
	}

	caso("identidade", func(t *testing.T, c conector.Conector, _ Mundo) {
		if c.Canal() == "" || c.Canal() != strings.ToLower(c.Canal()) {
			t.Fatalf("Canal() precisa ser um nome curto em minúsculas: %q", c.Canal())
		}
		if l := c.Limite(); l.Chamadas <= 0 || l.Janela <= 0 {
			t.Fatalf("Limite() precisa dizer a cota: %+v", l)
		}
		r := c.Recursos()
		if !r.Anuncios && !r.Pedidos {
			t.Fatal("Recursos() não declara nada")
		}
	})

	caso("url de autorização leva o state e o retorno", func(t *testing.T, c conector.Conector, _ Mundo) {
		u := c.URLAutorizacao("estado-123", "https://app.nitrous.test/retorno")
		if cl, ok := c.(conector.AutorizacaoComLoja); ok { // canal que precisa da loja (Shopify): a URL só existe com ela
			u = cl.URLAutorizacaoComLoja("estado-123", "https://app.nitrous.test/retorno", "loja-teste.myshopify.com")
		}
		// canal de retorno cadastrado no painel (Nuvemshop) não leva o endereço de retorno na URL: só o state
		if !strings.Contains(u, "estado-123") || (!c.Recursos().TokenPermanente && !strings.Contains(u, "app.nitrous.test")) {
			t.Fatalf("URL de autorização sem state ou retorno: %s", u)
		}
	})

	caso("trocar código", func(t *testing.T, c conector.Conector, m Mundo) {
		cred, conta := conectar(t, c, m)
		if cred.Acesso == "" || (cred.Renovacao == "" && !c.Recursos().TokenPermanente) || !cred.ExpiraEm.After(time.Now()) {
			t.Fatalf("credencial incompleta: acesso=%t renovação=%t expira=%v", cred.Acesso != "", cred.Renovacao != "", cred.ExpiraEm)
		}
		quer := m.Vendedor()
		if conta.ID != quer.ID || conta.Tipo != quer.Tipo || (conta.Tipo != "PJ" && conta.Tipo != "PF") {
			t.Fatalf("conta externa: %+v (esperava %+v)", conta, quer)
		}
		_, _, err := c.TrocarCodigo(ctx, m.CodigoInvalido(), "https://app.nitrous.test/retorno")
		var aut *conector.ErrAutenticacao
		if !errors.As(err, &aut) {
			t.Fatalf("código inválido deveria dar ErrAutenticacao: %v", err)
		}
	})

	caso("credencial nunca vira texto", func(t *testing.T, c conector.Conector, m Mundo) {
		cred, _ := conectar(t, c, m)
		for _, s := range []string{cred.String(), strings.TrimSpace(sprint(cred)), sprint(&cred)} {
			if strings.Contains(s, cred.Acesso) || (cred.Renovacao != "" && strings.Contains(s, cred.Renovacao)) {
				t.Fatalf("a credencial vazou ao virar texto: %s", s)
			}
		}
	})

	caso("renovar gira o refresh token", func(t *testing.T, c conector.Conector, m Mundo) {
		antiga, _ := conectar(t, c, m)
		if c.Recursos().TokenPermanente {
			// o canal não renova o acesso: pedir a renovação sempre exige reconectar
			_, err := c.Renovar(ctx, antiga)
			var aut *conector.ErrAutenticacao
			if !errors.As(err, &aut) {
				t.Fatalf("canal de token permanente deveria dar ErrAutenticacao ao renovar: %v", err)
			}
			semAcento(t, err, antiga)
			return
		}
		nova, err := c.Renovar(ctx, antiga)
		if err != nil {
			t.Fatalf("Renovar: %v", err)
		}
		if fixo, ok := m.(RefreshFixo); ok && fixo.RefreshFixo() {
			if nova.Acesso == "" || nova.Acesso == antiga.Acesso || nova.Renovacao != antiga.Renovacao {
				t.Fatal("neste canal o refresh token não gira: o acesso muda e a renovação continua a mesma")
			}
			if _, err := c.Renovar(ctx, antiga); err != nil {
				t.Fatalf("o refresh token fixo deveria valer novamente: %v", err)
			}
			return
		}
		if nova.Acesso == "" || nova.Renovacao == "" || nova.Acesso == antiga.Acesso || nova.Renovacao == antiga.Renovacao {
			t.Fatal("Renovar precisa devolver tokens novos (o canal gira o refresh token)")
		}
		_, err = c.Renovar(ctx, antiga) // o refresh antigo só valia uma vez
		var aut *conector.ErrAutenticacao
		if !errors.As(err, &aut) {
			t.Fatalf("refresh token reaproveitado deveria dar ErrAutenticacao: %v", err)
		}
		semAcento(t, err, antiga)
	})

	caso("token revogado vira erro de autenticação", func(t *testing.T, c conector.Conector, m Mundo) {
		cred, _ := conectar(t, c, m)
		m.RevogarTokens()
		_, err := c.ListarAnuncios(ctx, cred, "")
		var aut *conector.ErrAutenticacao
		if !errors.As(err, &aut) {
			t.Fatalf("esperava ErrAutenticacao: %v", err)
		}
		semAcento(t, err, cred)
		_, err = c.Renovar(ctx, cred)
		if !errors.As(err, &aut) {
			t.Fatalf("renovar depois de revogar deveria dar ErrAutenticacao: %v", err)
		}
	})

	caso("listar anúncios percorre todas as páginas sem repetir", func(t *testing.T, c conector.Conector, m Mundo) {
		cred, _ := conectar(t, c, m)
		var semeados []conector.Anuncio
		for _, id := range []string{"A1", "A2", "A3", "A4", "A5"} {
			semeados = append(semeados, conector.Anuncio{ExtID: id, Titulo: "Anúncio " + id, SKU: "SKU-" + id, Estado: "ativo", Preco: decimais("10.50"), Qtd: 3})
		}
		m.SemearAnuncios(semeados)
		vistos := map[string]bool{}
		cursor := ""
		for pag := 0; pag < 20; pag++ {
			p, err := c.ListarAnuncios(ctx, cred, cursor)
			if err != nil {
				t.Fatalf("ListarAnuncios: %v", err)
			}
			for _, a := range p.Itens {
				if vistos[a.ExtID] {
					t.Fatalf("anúncio repetido entre páginas: %s", a.ExtID)
				}
				vistos[a.ExtID] = true
				querSKU := "SKU-" + a.ExtID
				if e, ok := m.(SKUEhOID); ok && e.SKUEhOID() {
					querSKU = a.ExtID
				}
				if a.SKU != querSKU || !a.Preco.Equal(decimais("10.50")) || a.Qtd != 3 || a.Estado != "ativo" {
					t.Fatalf("anúncio mal lido: %+v", a)
				}
			}
			if p.Proximo == "" {
				break
			}
			cursor = p.Proximo
		}
		if len(vistos) != len(semeados) {
			t.Fatalf("veio %d anúncio(s), esperava %d", len(vistos), len(semeados))
		}
	})

	caso("obter anúncios ignora o que sumiu", func(t *testing.T, c conector.Conector, m Mundo) {
		cred, _ := conectar(t, c, m)
		m.SemearAnuncios([]conector.Anuncio{
			{ExtID: "A1", Titulo: "Um", Estado: "ativo", Preco: decimais("5"), Qtd: 1},
			{ExtID: "A2", Titulo: "Dois", Estado: "pausado", Preco: decimais("6"), Qtd: 0, Variacoes: []conector.Variacao{{ExtID: "V1", SKU: "S1", Qtd: 4}}},
		})
		out, err := c.ObterAnuncios(ctx, cred, []string{"A2", "A1", "FANTASMA"})
		if err != nil {
			t.Fatalf("ObterAnuncios: %v", err)
		}
		if len(out) != 2 {
			t.Fatalf("esperava 2 anúncios, veio %d", len(out))
		}
		for _, a := range out {
			if a.ExtID == "A2" && (len(a.Variacoes) != 1 || a.Variacoes[0].ExtID != "V1" || a.Variacoes[0].Qtd != 4) {
				t.Fatalf("variação mal lida: %+v", a)
			}
		}
	})

	caso("atualizar estoque e preço", func(t *testing.T, c conector.Conector, m Mundo) {
		cred, _ := conectar(t, c, m)
		m.SemearAnuncios([]conector.Anuncio{
			{ExtID: "A1", Estado: "ativo", Preco: decimais("5"), Qtd: 1},
			{ExtID: "A2", Estado: "ativo", Preco: decimais("6"), Qtd: 0, Variacoes: []conector.Variacao{{ExtID: "V1", Qtd: 4}, {ExtID: "V2", Qtd: 9}}},
		})
		if err := c.AtualizarEstoque(ctx, cred, conector.Alvo{AnuncioExtID: "A1"}, 7); err != nil {
			t.Fatalf("AtualizarEstoque: %v", err)
		}
		if err := c.AtualizarEstoque(ctx, cred, conector.Alvo{AnuncioExtID: "A2", VariacaoExtID: "V1"}, 2); err != nil {
			t.Fatalf("AtualizarEstoque (variação): %v", err)
		}
		if err := c.AtualizarPreco(ctx, cred, conector.Alvo{AnuncioExtID: "A1"}, decimais("12.90")); err != nil {
			t.Fatalf("AtualizarPreco: %v", err)
		}
		a1, _ := m.Anuncio("A1")
		a2, _ := m.Anuncio("A2")
		if a1.Qtd != 7 || !a1.Preco.Equal(decimais("12.90")) {
			t.Fatalf("A1 no canal: %+v", a1)
		}
		if a2.Variacoes[0].Qtd != 2 || a2.Variacoes[1].Qtd != 9 {
			t.Fatalf("a variação certa deveria mudar e a outra não: %+v", a2.Variacoes)
		}
		// repetir a mesma atualização é seguro (idempotente)
		if err := c.AtualizarEstoque(ctx, cred, conector.Alvo{AnuncioExtID: "A1"}, 7); err != nil {
			t.Fatalf("repetir AtualizarEstoque: %v", err)
		}
	})

	caso("limite de chamadas vira ErrLimite com espera", func(t *testing.T, c conector.Conector, m Mundo) {
		cred, _ := conectar(t, c, m)
		m.SemearAnuncios([]conector.Anuncio{{ExtID: "A1", Estado: "ativo", Preco: decimais("5"), Qtd: 1}})
		m.LimitarProximas(1, 7*time.Second)
		err := c.AtualizarEstoque(ctx, cred, conector.Alvo{AnuncioExtID: "A1"}, 1)
		var lim *conector.ErrLimite
		if !errors.As(err, &lim) || lim.Espera <= 0 {
			t.Fatalf("esperava ErrLimite com espera: %v", err)
		}
		if lim.Espera != 7*time.Second {
			t.Fatalf("a espera deveria seguir o Retry-After do canal (7s): %v", lim.Espera)
		}
	})

	caso("Retry-After absurdo ou inválido não trava a fila", func(t *testing.T, c conector.Conector, m Mundo) {
		cred, _ := conectar(t, c, m)
		m.SemearAnuncios([]conector.Anuncio{{ExtID: "A1", Estado: "ativo", Preco: decimais("5"), Qtd: 1}})
		espera := func(retryAfter string) time.Duration {
			t.Helper()
			m.LimitarProximasCom(1, retryAfter)
			err := c.AtualizarEstoque(ctx, cred, conector.Alvo{AnuncioExtID: "A1"}, 1)
			var lim *conector.ErrLimite
			if !errors.As(err, &lim) || lim.Espera <= 0 {
				t.Fatalf("Retry-After %q: esperava ErrLimite com espera: %v", retryAfter, err)
			}
			return lim.Espera
		}
		// 999999999 s são 31 anos: o conector limita a uma hora.
		if e := espera("999999999"); e > time.Hour {
			t.Fatalf("Retry-After absurdo deveria parar em uma hora: %v", e)
		}
		// sem o cabeçalho, o conector usa a espera padrão dele; valor que não é número cai na mesma espera.
		padrao := espera("")
		if padrao > time.Hour {
			t.Fatalf("espera padrão acima de uma hora: %v", padrao)
		}
		if e := espera("abc"); e != padrao {
			t.Fatalf("Retry-After inválido deveria usar a espera padrão (%v): %v", padrao, e)
		}
	})

	caso("reset em milissegundos absurdo não trava a fila", func(t *testing.T, c conector.Conector, m Mundo) {
		mr, ok := m.(MundoComReset)
		if !ok {
			t.Skip("o canal não diz a espera num cabeçalho de reset")
		}
		cred, _ := conectar(t, c, m)
		m.SemearAnuncios([]conector.Anuncio{{ExtID: "A1", Estado: "ativo", Preco: decimais("5"), Qtd: 1}})
		espera := func(reset string) time.Duration {
			t.Helper()
			mr.LimitarProximasComReset(1, reset)
			err := c.AtualizarEstoque(ctx, cred, conector.Alvo{AnuncioExtID: "A1"}, 1)
			var lim *conector.ErrLimite
			if !errors.As(err, &lim) || lim.Espera <= 0 {
				t.Fatalf("reset %q: esperava ErrLimite com espera: %v", reset, err)
			}
			return lim.Espera
		}
		// o reset é lido em milissegundos
		if e := espera("2500"); e != 2500*time.Millisecond {
			t.Fatalf("reset de 2500 ms deveria esperar 2,5 s: %v", e)
		}
		// 2000000000 ms são 23 dias: o conector limita a uma hora (e não cai na espera padrão).
		if e := espera("2000000000"); e != time.Hour {
			t.Fatalf("reset absurdo deveria parar em uma hora: %v", e)
		}
	})

	caso("erro do servidor vira ErrIndisponivel", func(t *testing.T, c conector.Conector, m Mundo) {
		cred, _ := conectar(t, c, m)
		m.FalharProximas(1)
		_, err := c.ListarAnuncios(ctx, cred, "")
		var ind *conector.ErrIndisponivel
		if !errors.As(err, &ind) {
			t.Fatalf("esperava ErrIndisponivel: %v", err)
		}
	})

	caso("recusa por regra vira ErrRegra com o motivo", func(t *testing.T, c conector.Conector, m Mundo) {
		cred, _ := conectar(t, c, m)
		m.SemearAnuncios([]conector.Anuncio{{ExtID: "A1", Estado: "ativo", Preco: decimais("5"), Qtd: 1}})
		m.RecusarProxima("Preço abaixo do mínimo permitido.")
		err := c.AtualizarPreco(ctx, cred, conector.Alvo{AnuncioExtID: "A1"}, decimais("0.01"))
		if regra, ok := conector.Regra(err); !ok || strings.TrimSpace(regra.Msg) == "" {
			t.Fatalf("esperava ErrRegra com motivo: %v", err)
		}
	})

	caso("pedidos: listar desde uma data e obter", func(t *testing.T, c conector.Conector, m Mundo) {
		cred, _ := conectar(t, c, m)
		base := time.Now().UTC().Truncate(time.Second).Add(-48 * time.Hour)
		var peds []conector.PedidoCanal
		for i, id := range []string{"P1", "P2", "P3", "P4", "P5"} {
			peds = append(peds, conector.PedidoCanal{ExtID: id, ExtPackID: "K" + id, Status: "pago", CriadoEm: base.Add(time.Duration(i) * time.Hour), Total: decimais("30"), Comprador: "comprador_" + id,
				Itens: []conector.ItemPedido{{AnuncioExtID: "A1", SKU: "SKU-A1", Qtd: 2, Preco: decimais("15")}}})
		}
		m.SemearPedidos(peds)
		vistos := map[string]bool{}
		cursor := ""
		for pag := 0; pag < 20; pag++ {
			p, err := c.ListarPedidos(ctx, cred, base.Add(2*time.Hour), cursor)
			if err != nil {
				t.Fatalf("ListarPedidos: %v", err)
			}
			for _, x := range p.Itens {
				vistos[x.ExtID] = true
			}
			if p.Proximo == "" {
				break
			}
			cursor = p.Proximo
		}
		if len(vistos) != 3 || !vistos["P3"] || !vistos["P4"] || !vistos["P5"] {
			t.Fatalf("o filtro «desde» deveria trazer P3, P4 e P5: %v", vistos)
		}
		p, err := c.ObterPedido(ctx, cred, "P2")
		if err != nil {
			t.Fatalf("ObterPedido: %v", err)
		}
		if p.ExtID != "P2" || p.Status != "pago" || !p.Total.Equal(decimais("30")) || len(p.Itens) != 1 || p.Itens[0].Qtd != 2 || p.Itens[0].SKU != "SKU-A1" {
			t.Fatalf("pedido mal lido: %+v", p)
		}
		if _, err := c.ObterPedido(ctx, cred, "NAO-EXISTE"); err == nil {
			t.Fatal("pedido inexistente deveria dar erro")
		}
	})

	caso("enviar NF-e", func(t *testing.T, c conector.Conector, m Mundo) {
		cred, _ := conectar(t, c, m)
		if !c.Recursos().NFe {
			if err := c.EnviarNFe(ctx, cred, "P1", strings.Repeat("1", 44), []byte("<x/>")); !errors.Is(err, conector.ErrNaoSuportado) {
				t.Fatalf("canal sem NF-e deveria dar ErrNaoSuportado: %v", err)
			}
			return
		}
		m.SemearPedidos([]conector.PedidoCanal{
			{ExtID: "P1", Status: "pago", CriadoEm: time.Now(), Total: decimais("10")},
			{ExtID: "P2", Status: "pago", CriadoEm: time.Now(), Total: decimais("10")},
		})
		chave := strings.Repeat("1", 44)
		// a chave de acesso vem dentro do XML da nota (o Mercado Livre a lê de lá)
		xml := []byte(`<nfeProc><NFe><infNFe Id="NFe` + chave + `"/></NFe></nfeProc>`)
		if err := c.EnviarNFe(ctx, cred, "P1", chave, xml); err != nil {
			t.Fatalf("EnviarNFe: %v", err)
		}
		if m.ChaveDaNota("P1") != chave {
			t.Fatal("o canal não guardou a chave da nota")
		}
		err := c.EnviarNFe(ctx, cred, "P2", chave, xml) // a mesma nota em outro pedido
		if regra, ok := conector.Regra(err); !ok || strings.TrimSpace(regra.Msg) == "" {
			t.Fatalf("chave repetida em outro pedido deveria dar ErrRegra: %v", err)
		}
	})

	caso("avisos: o válido passa e o adulterado não", func(t *testing.T, c conector.Conector, m Mundo) {
		if sem, ok := m.(SemAvisos); ok && sem.SemAvisos() {
			corpo, cab := m.Aviso(m.Vendedor().ID, "pedidos", "P1", "n-1")
			if _, err := c.LerAviso(corpo, cab); !errors.Is(err, conector.ErrAvisoInvalido) {
				t.Fatalf("canal sem avisos deveria recusar todos: %v", err)
			}
			return
		}
		corpo, cab := m.Aviso(m.Vendedor().ID, "pedidos", "P1", "n-1")
		avisos, err := c.LerAviso(corpo, cab)
		if err != nil || len(avisos) != 1 {
			t.Fatalf("LerAviso: %v %+v", err, avisos)
		}
		if a := avisos[0]; a.ExtContaID != m.Vendedor().ID || a.Topico == "" || a.Recurso == "" {
			t.Fatalf("aviso mal lido: %+v", a)
		}
		corpo, cab = m.AvisoAdulterado()
		if _, err := c.LerAviso(corpo, cab); !errors.Is(err, conector.ErrAvisoInvalido) {
			t.Fatalf("aviso adulterado deveria dar ErrAvisoInvalido: %v", err)
		}
		if _, err := c.LerAviso([]byte("não é json"), http.Header{}); !errors.Is(err, conector.ErrAvisoInvalido) {
			t.Fatalf("lixo deveria dar ErrAvisoInvalido: %v", err)
		}
	})

	caso("contexto cancelado interrompe a chamada", func(t *testing.T, c conector.Conector, m Mundo) {
		cred, _ := conectar(t, c, m)
		cctx, cancela := context.WithCancel(ctx)
		cancela()
		if _, err := c.ListarAnuncios(cctx, cred, ""); err == nil {
			t.Fatal("com o contexto cancelado a chamada deveria falhar")
		}
	})
}

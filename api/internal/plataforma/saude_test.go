package plataforma

import (
	"slices"
	"testing"
	"time"

	"nitrous/api/internal/platform/br"
)

// CD-38: as regras da nota, com datas fixas.
func TestNotaDeSaude(t *testing.T) {
	agora := time.Date(2031, 3, 12, 12, 0, 0, 0, br.Local())
	dias := func(n int) *time.Time { d := agora.AddDate(0, 0, n); return &d }
	// saudável: cliente antigo, com venda e acesso hoje
	base := sinais{situacao: "ativa", criada: agora.AddDate(-1, 0, 0), ultimoAcesso: dias(0), temVenda: true, usoAtual: 1}
	com := func(mudar func(*sinais)) sinais { x := base; mudar(&x); return x }
	uso := func(ant, atual int64) sinais {
		return com(func(x *sinais) { x.temBase, x.usoAnt, x.usoAtual = true, ant, atual })
	}

	casos := []struct {
		nome   string
		x      sinais
		nota   int
		faixa  string
		acao   string
		hoje   bool
		motivo string
	}{
		{"sem motivo", base, 100, "boa", "", false, ""},
		{"queda de 39%", uso(100, 61), 100, "boa", "", false, ""},
		{"queda de 40%", uso(100, 60), 80, "boa", acaoLigacao, false, "Uso em queda de 40%"},
		{"queda de 70%", uso(100, 30), 70, "atencao", acaoLigacao, true, "Uso em queda de 70%"},
		{"uso parado", uso(100, 0), 60, "atencao", acaoLigacao, true, "Uso do sistema parado há 14 dias"},
		{"crescimento oferece plano", uso(100, 150), 100, "boa", acaoOferta, true, "Uso em crescimento de 50%"},
		{"sem base não compara", com(func(x *sinais) { x.usoAnt, x.usoAtual = 100, 0 }), 100, "boa", "", false, ""},
		{"acesso há 7 dias", com(func(x *sinais) { x.ultimoAcesso = dias(-7) }), 100, "boa", "", false, ""},
		{"acesso há 8 dias", com(func(x *sinais) { x.ultimoAcesso = dias(-8) }), 90, "boa", acaoLigacao, false, "Sem acesso há 8 dias"},
		{"acesso há 15 dias", com(func(x *sinais) { x.ultimoAcesso = dias(-15) }), 80, "boa", acaoLigacao, false, "Sem acesso há 15 dias"},
		// B1: quem para de usar há mais de 28 dias já não tem janela de comparação, e continua parado
		{"parado há 2 meses", com(func(x *sinais) { x.usoAtual, x.ultimoAcesso = 0, dias(-60) }), 40, "atencao", acaoLigacao, true, "Uso do sistema parado há 14 dias"},
		{"sem atividade, com acesso há 14 dias", com(func(x *sinais) { x.usoAtual, x.ultimoAcesso = 0, dias(-14) }), 90, "boa", acaoLigacao, false, "Sem acesso há 14 dias"},
		{"cadastro recente sem atividade", com(func(x *sinais) { x.criada, x.usoAtual, x.ultimoAcesso = agora.AddDate(0, 0, -20), 0, dias(-15) }), 80, "boa", acaoLigacao, false, "Sem acesso há 15 dias"},
		{"teste a vencer sem venda", com(func(x *sinais) { x.situacao, x.temVenda, x.testeAte = "teste", false, dias(2) }), 65, "atencao", acaoImplantacao, true, "Teste vence em 2 dias"},
		{"teste com 4 dias", com(func(x *sinais) { x.situacao, x.testeAte = "teste", dias(4) }), 100, "boa", "", false, ""},
		{"cliente novo sem venda", com(func(x *sinais) { x.criada, x.temVenda = agora.AddDate(0, 0, -29), false }), 80, "boa", acaoImplantacao, false, "Sem primeira venda"},
		{"cliente de 30 dias sem venda", com(func(x *sinais) { x.criada, x.temVenda = agora.AddDate(0, 0, -30), false }), 100, "boa", "", false, ""},
		{"certificado em 9 dias e WhatsApp", com(func(x *sinais) { x.certificadoAte, x.whatsappCaiu = dias(9), true }), 70, "atencao", acaoAviso, true, "Certificado digital vence em 9 dias"},
		{"certificado em 31 dias", com(func(x *sinais) { x.certificadoAte = dias(31) }), 100, "boa", "", false, ""},
		{"certificado vencido", com(func(x *sinais) { x.certificadoAte = dias(-1) }), 75, "boa", acaoAviso, false, "Certificado digital vencido"},
		{"tudo junto não passa de zero", com(func(x *sinais) {
			x.temBase, x.usoAnt, x.usoAtual, x.ultimoAcesso, x.certificadoAte = true, 100, 0, nil, dias(-1)
			x.situacao, x.temVenda, x.testeAte = "teste", false, dias(-1)
		}), 0, "risco", acaoLigacao, true, "Teste encerrado"},
		{"contato hoje sai da lista do dia", com(func(x *sinais) {
			x.ultimoAcesso, x.whatsappCaiu, x.chamadoAberto, x.contatoHoje = dias(-20), true, true, true
		}), 55, "atencao", acaoLigacao, false, "WhatsApp desconectado"},
		{"retorno marcado adiante", com(func(x *sinais) { x.ultimoAcesso, x.whatsappCaiu, x.proximoContato = dias(-20), true, "2031-03-13" }), 65, "atencao", acaoLigacao, false, ""},
		{"retorno vencido volta à lista", com(func(x *sinais) { x.proximoContato = "2031-03-12" }), 100, "boa", acaoRetorno, true, ""},
	}
	for _, c := range casos {
		n := calcularSaude(c.x, agora)
		if n.nota != c.nota || faixaDaNota(n.nota) != c.faixa || n.acao != c.acao || n.hoje != c.hoje || (c.motivo != "" && !slices.Contains(n.motivos, c.motivo)) {
			t.Errorf("%s: %+v faixa %s", c.nome, n, faixaDaNota(n.nota))
		}
	}
}

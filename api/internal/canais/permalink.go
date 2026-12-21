package canais

import "nitrous/api/internal/platform/rede"

// permalinkSeguro devolve o endereço do anúncio no canal só quando é um http(s) com servidor e sem «usuário:senha@»; qualquer outra
// coisa (javascript:, data:, //servidor, texto solto) volta vazia (SEG-34). O endereço é texto de terceiro (o canal, ou a URL da
// loja que o lojista escreveu) e a tela o põe num `href`; o anúncio continua sincronizando, só fica sem o link.
func permalinkSeguro(bruto string) string {
	if bruto == "" {
		return ""
	}
	if _, motivo := rede.ValidarURL(bruto, rede.Regras{SemUsuario: true, ExigeHost: true}); motivo != rede.URLOk {
		return ""
	}
	return bruto
}

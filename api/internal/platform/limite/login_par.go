package limite

import (
	"time"

	"nitrous/api/internal/platform/texto"
)

const (
	// LoginTetoFator: o teto de falhas do e-mail inteiro (todos os IPs) é este múltiplo do limite por e-mail e IP.
	LoginTetoFator = 4
	// LoginTetoChaves: quantas chaves cada limitador do login guarda na memória (e-mails e IPs inventados não a fazem crescer sem fim).
	LoginTetoChaves = 100000
)

// LoginPar é o limite de tentativas de entrar com senha (empresa e portal do contador, SEG-28), em dois níveis:
//   - o par e-mail + IP: toda tentativa gasta vaga e o acerto zera. Quem não é o dono do e-mail trava só o próprio IP, nunca o dono;
//   - o teto do e-mail inteiro, de qualquer IP, bem mais folgado (n × fator) e que só conta senha errada (ErroDeSenha): muitas
//     falhas vindas de vários IPs ainda travam a conta, mas quem apenas conhece o e-mail não consegue.
//
// O e-mail é normalizado aqui dentro (texto.NormalizarEmail) e o IP vira a chave de rede (ChaveIP, IPv6 pelo /64): quem chama passa
// os valores crus e as duas pontas do mesmo fluxo (entrar, aceitar convite, redefinir a senha) sempre usam a mesma chave.
type LoginPar struct {
	janela time.Duration
	par    *Limitador // chave: e-mail|rede
	email  *Limitador // chave: e-mail; só senha errada
}

// NovoLoginPar cria o limite: n tentativas por e-mail e IP na janela e n × fator senhas erradas por e-mail (qualquer IP).
func NovoLoginPar(n int, janela time.Duration, fator int) *LoginPar {
	p := &LoginPar{janela: janela, par: NovoLimitador(n, janela), email: NovoLimitador(n*fator, janela)}
	p.par.Teto, p.email.Teto = LoginTetoChaves, LoginTetoChaves
	return p
}

func chavePar(email, ip string) string {
	return texto.NormalizarEmail(email) + "|" + ChaveIP(ip)
}

// Permitir confere o teto do e-mail inteiro (sem gastar vaga: devolve a janela inteira como espera) e depois o par e-mail + IP, onde
// toda tentativa gasta uma vaga, até a senha certa. ok=false: o login deve responder 429 com a espera devolvida.
func (p *LoginPar) Permitir(email, ip string) (retry time.Duration, ok bool) {
	if p.email.Restam(texto.NormalizarEmail(email)) == 0 {
		return p.janela, false
	}
	return p.par.Permitir(chavePar(email, ip))
}

// ErroDeSenha conta uma senha errada para o teto do e-mail inteiro. Só senha errada de conta (ou de e-mail inexistente, para o
// limite não revelar quais cadastros existem) conta; a tentativa que não errou a senha não chama isto.
func (p *LoginPar) ErroDeSenha(email string) { p.email.Permitir(texto.NormalizarEmail(email)) }

// Zerar esquece as falhas do par e do e-mail inteiro (a senha certa).
func (p *LoginPar) Zerar(email, ip string) {
	p.par.Zerar(chavePar(email, ip))
	p.email.Zerar(texto.NormalizarEmail(email))
}

// ZerarEmail esquece as falhas do e-mail em todos os IPs e o teto do e-mail inteiro (a redefinição de senha).
func (p *LoginPar) ZerarEmail(email string) {
	e := texto.NormalizarEmail(email)
	p.par.ZerarPrefixo(e + "|")
	p.email.Zerar(e)
}

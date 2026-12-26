package segredo

import "crypto/hmac"

// Assinador dá a chave de assinatura de um link ou código (SEG-18): uma subchave HKDF do segredo mestre (NITROUS_JWT_SECRET) com
// um rótulo por finalidade, de modo que o que uma finalidade assina não vale em outra. A chave antiga (a que o link já enviado
// usou, cada finalidade com a sua forma) só vale enquanto a janela de compatibilidade (NITROUS_ASSINATURA_LEGADA, a mesma do
// ConferirAssinatura) estiver ligada. O formato de cada link não muda: só a chave.
type Assinador struct {
	nova, antiga []byte
	legado       bool
}

// NovoAssinador deriva a subchave de mestre para o rótulo. antiga é a chave que esta finalidade usava antes (vazia = nenhuma).
// A janela nasce ligada, como o padrão da variável; quem monta o app a ajusta com AceitarLegado.
func NovoAssinador(mestre []byte, rotulo string, antiga []byte) *Assinador {
	k, err := Subchave(mestre, rotulo)
	if err != nil { // HKDF-SHA256 só falha acima de 8160 bytes
		panic(err)
	}
	return &Assinador{nova: k, antiga: antiga, legado: true}
}

// AceitarLegado liga ou desliga a janela. Chame só na montagem, antes de atender requisições.
func (a *Assinador) AceitarLegado(sim bool) { a.legado = sim }

// Chave é a subchave desta finalidade: com ela se assina e se confere.
func (a *Assinador) Chave() []byte { return a.nova }

// Antiga é a chave de antes da SEG-18, ou nil fora da janela.
func (a *Assinador) Antiga() []byte {
	if !a.legado || len(a.antiga) == 0 {
		return nil
	}
	return a.antiga
}

// Confere diz se recebido é o MAC que mac(chave) calcula com a subchave ou, na janela, com a chave antiga. As duas contas rodam
// sempre e a comparação é em tempo constante: o tempo não diz qual chave valeu.
func (a *Assinador) Confere(mac func(chave []byte) []byte, recebido []byte) bool {
	return confere(a.nova, a.Antiga(), mac, recebido)
}

// ConfereSempreLegado é o Confere sem a janela: aceita a chave antiga mesmo com NITROUS_ASSINATURA_LEGADA desligada. Só para o que
// apenas retira um consentimento (link de descadastro, LGPD): quem forjasse a assinatura antiga só conseguiria descadastrar alguém,
// nunca consentir, e o link já enviado por e-mail nunca pode deixar de funcionar.
func (a *Assinador) ConfereSempreLegado(mac func(chave []byte) []byte, recebido []byte) bool {
	ant := a.antiga
	if len(ant) == 0 {
		ant = nil
	}
	return confere(a.nova, ant, mac, recebido)
}

// confere é a única comparação de MAC com subchave (e, se antiga != nil, com a chave antiga): as duas contas rodam sempre e a
// comparação é em tempo constante.
func confere(nova, antiga []byte, mac func(chave []byte) []byte, recebido []byte) bool {
	ok := hmac.Equal(mac(nova), recebido)
	if antiga != nil && hmac.Equal(mac(antiga), recebido) {
		ok = true
	}
	return ok
}

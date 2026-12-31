package iam

import "nitrous/api/internal/platform/segredo"

// assinadores reúne uma chave por finalidade para o que o iam assina com HMAC (SEG-18). Cada uma é uma subchave do
// NITROUS_JWT_SECRET (segredo.Subchave); a chave antiga de cada uma é a que o código usava antes, para o desafio, o código ou o
// link já enviado seguirem valendo na janela (NITROUS_ASSINATURA_LEGADA).
type assinadores struct {
	desafio *segredo.Assinador // desafio da verificação em duas etapas e a impressão da senha dentro dele
	codigos *segredo.Assinador // hash dos códigos de verificação e do destino (teto por destino)
	email   *segredo.Assinador // código e link de confirmação de e-mail
}

func novosAssinadores(mestre []byte) assinadores {
	return assinadores{
		desafio: segredo.NovoAssinador(mestre, "nitrous-2fa-desafio", append([]byte("nitrous-2fa-desafio:"), mestre...)),
		codigos: segredo.NovoAssinador(mestre, "nitrous-codigos", append([]byte("nitrous-codigos:"), mestre...)),
		email:   segredo.NovoAssinador(mestre, "nitrous-email-confirmacao", mestre),
	}
}

func (a assinadores) todos() []*segredo.Assinador {
	return []*segredo.Assinador{a.desafio, a.codigos, a.email}
}

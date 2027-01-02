package mail

import (
	"bytes"
	"io"
	"mime"
	netmail "net/mail"
	"net/textproto"
)

// Leitura do que chega de fora (CD-35): quem recebe e-mail usa estas duas funções; net/mail fica neste pacote (DUP-100).

// LerMensagem separa o cabeçalho e o corpo de uma mensagem bruta (RFC 5322).
func LerMensagem(bruto []byte) (textproto.MIMEHeader, io.Reader, error) {
	m, err := netmail.ReadMessage(bytes.NewReader(bruto))
	if err != nil {
		return nil, nil, err
	}
	return textproto.MIMEHeader(m.Header), m.Body, nil
}

// Endereco é um endereço lido de um cabeçalho, como veio (sem limpeza nem validação).
type Endereco struct{ Nome, Endereco string }

// LerEnderecos lê uma lista de endereços de um cabeçalho, decodificando os nomes com dec. Cabeçalho ilegível volta vazio.
func LerEnderecos(v string, dec *mime.WordDecoder) []Endereco {
	p := netmail.AddressParser{WordDecoder: dec}
	as, err := p.ParseList(v)
	if err != nil {
		return nil
	}
	out := make([]Endereco, len(as))
	for i, a := range as {
		out[i] = Endereco{Nome: a.Name, Endereco: a.Address}
	}
	return out
}

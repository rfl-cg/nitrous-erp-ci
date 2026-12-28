package pfx

import (
	"bytes"
	"errors"
)

const (
	berProfundidadeMax = 64
	berTamanhoMax      = 8 << 20
)

var errBER = errors.New("pkcs12: estrutura BER inválida")

// berParaDER reescreve um elemento BER como DER: comprimentos indefinidos viram definidos, comprimentos
// definidos viram a forma mínima e os tipos string universais construídos (OCTET STRING etc.,
// em pedaços) viram primitivos. Dados que já são DER voltam iguais. Só aceita um elemento e nada depois.
func berParaDER(in []byte) ([]byte, error) {
	if len(in) > berTamanhoMax {
		return nil, errBER
	}
	var saida bytes.Buffer
	resto, err := berElemento(in, &saida, 0)
	if err != nil {
		return nil, err
	}
	if len(resto) != 0 {
		return nil, errors.New("pkcs12: trailing data found")
	}
	return saida.Bytes(), nil
}

// berCabecalho lê tag e comprimento. comprimento -1 = indefinido.
func berCabecalho(in []byte) (tag []byte, classe byte, numero int, construido bool, comprimento int, resto []byte, err error) {
	if len(in) < 2 {
		return nil, 0, 0, false, 0, nil, errBER
	}
	i := 1
	classe = in[0] >> 6
	construido = in[0]&0x20 != 0
	numero = int(in[0] & 0x1f)
	if numero == 0x1f {
		numero = 0
		for {
			if i >= len(in) || i > 4 {
				return nil, 0, 0, false, 0, nil, errBER
			}
			b := in[i]
			i++
			numero = numero<<7 | int(b&0x7f)
			if b&0x80 == 0 {
				break
			}
		}
	}
	tag = in[:i]
	if i >= len(in) {
		return nil, 0, 0, false, 0, nil, errBER
	}
	l := in[i]
	i++
	switch {
	case l < 0x80:
		comprimento = int(l)
	case l == 0x80:
		if !construido {
			return nil, 0, 0, false, 0, nil, errBER
		}
		comprimento = -1
	default:
		n := int(l & 0x7f)
		if n > 4 || i+n > len(in) {
			return nil, 0, 0, false, 0, nil, errBER
		}
		comprimento = 0
		for _, b := range in[i : i+n] {
			comprimento = comprimento<<8 | int(b)
		}
		i += n
		if comprimento < 0 || comprimento > berTamanhoMax {
			return nil, 0, 0, false, 0, nil, errBER
		}
	}
	return tag, classe, numero, construido, comprimento, in[i:], nil
}

func berEhFimDeConteudo(in []byte) bool { return len(in) >= 2 && in[0] == 0 && in[1] == 0 }

// stringConstruivel: tipos universais que o BER permite montar em pedaços.
func stringConstruivel(classe byte, numero int) bool {
	if classe != 0 {
		return false
	}
	switch numero {
	case 4, 12, 18, 19, 20, 22, 23, 24, 25, 26, 27, 28, 30:
		return true
	}
	return false
}

func escreverDER(w *bytes.Buffer, tag []byte, conteudo []byte) {
	w.Write(tag)
	n := len(conteudo)
	switch {
	case n < 0x80:
		w.WriteByte(byte(n))
	case n < 0x100:
		w.Write([]byte{0x81, byte(n)})
	case n < 0x10000:
		w.Write([]byte{0x82, byte(n >> 8), byte(n)})
	case n < 0x1000000:
		w.Write([]byte{0x83, byte(n >> 16), byte(n >> 8), byte(n)})
	default:
		w.Write([]byte{0x84, byte(n >> 24), byte(n >> 16), byte(n >> 8), byte(n)})
	}
	w.Write(conteudo)
}

// berElemento converte o primeiro elemento de in para DER em w e devolve o que sobrou.
func berElemento(in []byte, w *bytes.Buffer, nivel int) ([]byte, error) {
	if nivel > berProfundidadeMax {
		return nil, errBER
	}
	tag, classe, numero, construido, comprimento, resto, err := berCabecalho(in)
	if err != nil {
		return nil, err
	}
	if !construido {
		if comprimento > len(resto) {
			return nil, errBER
		}
		escreverDER(w, tag, resto[:comprimento])
		return resto[comprimento:], nil
	}

	var corpo []byte
	if comprimento >= 0 {
		if comprimento > len(resto) {
			return nil, errBER
		}
		corpo, resto = resto[:comprimento], resto[comprimento:]
	} else {
		corpo = resto
	}
	indefinido := comprimento < 0

	if stringConstruivel(classe, numero) {
		var junto []byte
		var fim []byte
		junto, fim, err = berPedacos(corpo, indefinido, nivel+1)
		if err != nil {
			return nil, err
		}
		if indefinido {
			resto = fim
		}
		escreverDER(w, []byte{tag[0] &^ 0x20}, junto)
		return resto, nil
	}

	var filhos bytes.Buffer
	for {
		if indefinido && berEhFimDeConteudo(corpo) {
			corpo = corpo[2:]
			break
		}
		if len(corpo) == 0 {
			if indefinido {
				return nil, errBER
			}
			break
		}
		corpo, err = berElemento(corpo, &filhos, nivel+1)
		if err != nil {
			return nil, err
		}
	}
	if indefinido {
		resto = corpo
	}
	escreverDER(w, tag, filhos.Bytes())
	return resto, nil
}

// berPedacos concatena o conteúdo dos pedaços de uma string construída. Devolve o que sobrou
// depois do fim de conteúdo (só no indefinido).
func berPedacos(corpo []byte, indefinido bool, nivel int) (junto []byte, resto []byte, err error) {
	if nivel > berProfundidadeMax {
		return nil, nil, errBER
	}
	for {
		if indefinido && berEhFimDeConteudo(corpo) {
			return junto, corpo[2:], nil
		}
		if len(corpo) == 0 {
			if indefinido {
				return nil, nil, errBER
			}
			return junto, nil, nil
		}
		_, _, _, construido, comprimento, r, e := berCabecalho(corpo)
		if e != nil {
			return nil, nil, e
		}
		if !construido {
			if comprimento > len(r) {
				return nil, nil, errBER
			}
			junto = append(junto, r[:comprimento]...)
			corpo = r[comprimento:]
			continue
		}
		var interno []byte
		if comprimento >= 0 {
			if comprimento > len(r) {
				return nil, nil, errBER
			}
			interno, _, e = berPedacos(r[:comprimento], false, nivel+1)
			corpo = r[comprimento:]
		} else {
			interno, corpo, e = berPedacos(r, true, nivel+1)
		}
		if e != nil {
			return nil, nil, e
		}
		junto = append(junto, interno...)
	}
}

// juntarOctetos concatena os pedaços (OCTET STRINGs, talvez aninhados) de um [0] implícito construído,
// já em DER (conteúdo do elemento, sem o cabeçalho).
func juntarOctetos(corpo []byte) ([]byte, error) {
	junto, _, err := berPedacos(corpo, false, 0)
	return junto, err
}

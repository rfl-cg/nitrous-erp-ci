package planilha

import (
	"bytes"
	"encoding/csv"
	"errors"
	"io"
	"strings"
	"unicode/utf8"

	"nitrous/api/internal/platform/texto"
)

// Erros de LerCSV. Cada chamador troca pelo texto da sua tela (o assistente de importação, o de-para e o conector do Mercado
// Pago têm mensagens próprias, que não mudam); quem não tratar recebe estes textos.
var (
	ErrCSVBinario        = errors.New("o arquivo não é um CSV de texto")
	ErrCSVIlegivel       = errors.New("não foi possível ler o CSV")
	ErrCSVRegistroLongo  = errors.New("o CSV tem um registro longo demais")
	ErrCSVMuitosRegistro = errors.New("o CSV tem registros demais")
)

// OpcoesCSV são os limites e as tolerâncias de cada chamador de LerCSV. O zero de cada campo é «sem isso»: o leitor comum
// não impõe teto nenhum a quem não pediu (o Mercado Pago e o de-para não tinham, e continuam sem).
type OpcoesCSV struct {
	// SepPadrao é o separador quando a 1ª linha não decide (nenhum ";" nem "," ou empate). Vazio = ';'.
	SepPadrao rune
	// Tabulacao aceita a tabulação como separador quando a 1ª linha não tem ";" (planilha colada do Excel).
	Tabulacao bool
	// PontoVirgulaPrimeiro dá precedência ao ";": com um ";" que seja na 1ª linha, ele é o separador, mesmo com mais vírgulas
	// (cabeçalho como «Conta, código completo, nome;Tipo»). Sem isso vale o mais frequente entre ";" e ",".
	PontoVirgulaPrimeiro bool
	// Latin1 converte o que não for UTF-8 válido do Windows-1252 (o "Latin-1" das planilhas exportadas).
	Latin1 bool
	// RecusarBinario devolve ErrCSVBinario se o arquivo tiver um byte NUL.
	RecusarBinario bool
	// MaxRegistroBytes e MaxSeparadores recusam (ErrCSVRegistroLongo) o registro lógico maior, antes de o csv.Reader montá-lo na memória.
	MaxRegistroBytes int
	MaxSeparadores   int
	// MaxRegistros recusa (ErrCSVMuitosRegistro) o arquivo com mais registros do que isto, já na leitura (o cabeçalho conta).
	MaxRegistros int
	// Registro trata cada registro lido: devolve o registro ajustado (vazio = pular) ou um erro, que LerCSV devolve como veio.
	Registro func(rec []string) ([]string, error)
}

// LerCSV é o único leitor de CSV do sistema: tira o BOM, converte Latin-1 se pedido, escolhe o separador pela 1ª linha
// (";" ou ","; tabulação se OpcoesCSV.Tabulacao), aceita aspas soltas (LazyQuotes) e registros de larguras diferentes, e
// aplica os tetos de OpcoesCSV. Fora deste pacote ninguém chama csv.NewReader (guarda em platform/arq).
func LerCSV(b []byte, opc OpcoesCSV) ([][]string, error) {
	if opc.RecusarBinario && bytes.IndexByte(b, 0) >= 0 {
		return nil, ErrCSVBinario
	}
	txt := string(b)
	if opc.Latin1 {
		txt = latin1ParaUTF8(b)
	}
	txt = texto.SemBOM(txt)
	r := csv.NewReader(strings.NewReader(txt))
	r.FieldsPerRecord = -1
	r.LazyQuotes = true
	r.Comma = separador(txt, opc)
	if opc.MaxRegistroBytes > 0 || opc.MaxSeparadores > 0 {
		// O encoding/csv monta a linha inteira na memória antes de devolvê-la (uma linha de 15 MB só de ";" viram 15
		// milhões de campos): o registro longo demais é recusado antes, e o resto é lido registro a registro.
		if err := recusarRegistroLongo(txt, byte(r.Comma), opc.MaxRegistroBytes, opc.MaxSeparadores); err != nil {
			return nil, err
		}
	}
	var out [][]string
	for {
		rec, err := r.Read()
		if err == io.EOF {
			return out, nil
		}
		if err != nil {
			return nil, ErrCSVIlegivel
		}
		if opc.Registro != nil {
			if rec, err = opc.Registro(rec); err != nil {
				return nil, err
			}
			if len(rec) == 0 {
				continue
			}
		}
		out = append(out, rec)
		if opc.MaxRegistros > 0 && len(out) > opc.MaxRegistros {
			return nil, ErrCSVMuitosRegistro
		}
	}
}

// separador escolhe o separador pela 1ª linha: o mais frequente entre ";" e ","; a tabulação, se aceita e sem nenhum ";".
func separador(txt string, opc OpcoesCSV) rune {
	primeira, _, _ := strings.Cut(txt, "\n")
	pv, vg := strings.Count(primeira, ";"), strings.Count(primeira, ",")
	switch {
	case opc.PontoVirgulaPrimeiro && pv > 0:
		return ';'
	case opc.Tabulacao && pv == 0 && strings.Contains(primeira, "\t"):
		return '\t'
	case pv > vg:
		return ';'
	case vg > pv:
		return ','
	case opc.SepPadrao != 0:
		return opc.SepPadrao
	}
	return ';'
}

// recusarRegistroLongo percorre o CSV uma vez, sem alocar, seguindo as regras de aspas do encoding/csv com LazyQuotes, e recusa
// o registro lógico (que pode ter várias linhas físicas, pois o campo entre aspas guarda quebras de linha) maior que o limite
// antes de o csv.Reader montá-lo na memória:
//   - a aspa só abre campo entre aspas se for o primeiro caractere do campo;
//   - dentro do campo entre aspas, "" é uma aspa escapada;
//   - a aspa seguida de separador ou de fim de linha fecha o campo;
//   - a aspa seguida de outra coisa é uma aspa literal (o campo continua entre aspas);
//   - fora de aspas, a aspa no meio do campo (TV 50" LED) é literal e não abre nada.
//
// Não conta aspas em pares de propósito: uma aspa literal no meio do campo faria o resto do arquivo parecer "dentro de aspas".
// Limite 0 = sem esse limite.
func recusarRegistroLongo(txt string, sep byte, maxBytes, maxSeps int) error {
	const (
		inicio   = iota // começo do campo
		solto           // campo sem aspas
		aspas           // dentro de campo entre aspas
		fechando        // vi uma aspa dentro de campo entre aspas
	)
	estado, tamanho, seps := inicio, 0, 0
	for i := 0; i < len(txt); i++ {
		c := txt[i]
		if c == '\r' && i+1 < len(txt) && txt[i+1] == '\n' {
			tamanho++ // o csv.Reader trata \r\n como \n: o \r não muda o estado
			continue
		}
		tamanho++
		if maxBytes > 0 && tamanho > maxBytes {
			return ErrCSVRegistroLongo
		}
		switch estado {
		case inicio:
			switch c {
			case '"':
				estado = aspas
			case sep:
				seps++
			case '\n':
				tamanho, seps = 0, 0
			default:
				estado = solto
			}
		case solto:
			switch c {
			case sep:
				seps++
				estado = inicio
			case '\n':
				tamanho, seps, estado = 0, 0, inicio
			}
		case aspas:
			if c == '"' {
				estado = fechando
			}
		case fechando:
			switch c {
			case '"': // "" é aspa escapada
				estado = aspas
			case sep:
				seps++
				estado = inicio
			case '\n':
				tamanho, seps, estado = 0, 0, inicio
			default: // aspa literal: o campo segue entre aspas
				estado = aspas
			}
		}
		if maxSeps > 0 && seps > maxSeps {
			return ErrCSVRegistroLongo
		}
	}
	return nil
}

// latin1ParaUTF8 devolve o texto do CSV em UTF-8: o que não for UTF-8 válido vem do Windows-1252 (o "Latin-1" das planilhas exportadas).
func latin1ParaUTF8(data []byte) string {
	if utf8.Valid(data) {
		return string(data)
	}
	return texto.DeLatin1(data, true)
}

// SeguroTexto é o SeguroCSV de uma célula só e sem as exceções de número e telefone: todo texto que começa com = + - @ (mesmo
// depois de espaços ou de apóstrofos), tab ou CR ganha o apóstrofo. É o que o arquivo contábil usa (códigos de conta e
// históricos nunca são números a calcular).
func SeguroTexto(s string) string {
	if !precisaApostrofo(s) {
		return s
	}
	return "'" + s
}

// DesfazerSeguroCSV tira o apóstrofo que SeguroTexto e SeguroCSV põem na exportação, para o arquivo exportado voltar igual na
// importação (também o de « =1+1», com espaço na frente, e o de «'=x», que sai com dois apóstrofos).
func DesfazerSeguroCSV(s string) string {
	if len(s) >= 2 && s[0] == '\'' && precisaApostrofo(s[1:]) {
		return s[1:]
	}
	return s
}

package sefaz

import (
	"context"
	"fmt"
	"github.com/beevik/etree"
	"nitrous/api/internal/fiscal"
	"nitrous/api/internal/platform/br"
	"strconv"
	"time"
	"unicode/utf8"
)

const condicaoCCe = "A Carta de Correcao e disciplinada pelo paragrafo 1o-A do art. 7o do Convenio S/N, de 15 de dezembro de 1970 e pode ser utilizada para regularizacao de erro ocorrido na emissao de documento fiscal, desde que o erro nao esteja relacionado com: I - as variaveis que determinam o valor do imposto tais como: base de calculo, aliquota, diferenca de preco, quantidade, valor da operacao ou da prestacao; II - a correcao de dados cadastrais que implique mudanca do remetente ou do destinatario; III - a data de emissao ou de saida."

func (c *Cliente) Cancelar(ctx context.Context, v fiscal.Evento) (fiscal.Retorno, error) {
	if v.ChaveSubstituta != "" {
		return c.evento(ctx, v, "110112")
	}
	return c.evento(ctx, v, "110111")
}
func (c *Cliente) CartaCorrecao(ctx context.Context, v fiscal.Evento) (fiscal.Retorno, error) {
	if c.cfg.Modelo != 55 {
		return fiscal.Retorno{}, fmt.Errorf("carta de correção não permitida para NFC-e")
	}
	return c.evento(ctx, v, "110110")
}

// VincularPagamento envia o evento 110300 (NT 2026.006 v1.01, §4): liga uma transação de pagamento a uma NF-e ou NFC-e já autorizada.
// Cada evento leva uma transação (gPgto 1-1); o autor é o emitente (tpAutor 1).
func (c *Cliente) VincularPagamento(ctx context.Context, v fiscal.Evento) (fiscal.Retorno, error) {
	return c.evento(ctx, v, "110300")
}

// CancelarVinculo envia o evento genérico 110001 (NT 2025.002 RTC, §8.13) para cancelar um 110300 registrado. Evento.Sequencia é o
// nSeqEvento do 110300 cancelado e Evento.ProtocoloEvento, o protocolo dele.
func (c *Cliente) CancelarVinculo(ctx context.Context, v fiscal.Evento) (fiscal.Retorno, error) {
	v.TipoEventoAlvo = "110300"
	return c.evento(ctx, v, "110001")
}

var _ fiscal.EmissorVinculo = (*Cliente)(nil)

func (c *Cliente) evento(ctx context.Context, v fiscal.Evento, tipo string) (fiscal.Retorno, error) {
	cancelamento := tipo == "110111" || tipo == "110112"
	vinculo := tipo == "110300" || tipo == "110001"
	manifestacao := tipo == "210210" || tipo == "210200" || tipo == "210220" || tipo == "210240"
	if err := ValidarChave(v.Chave); err != nil {
		return fiscal.Retorno{}, err
	}
	if !manifestacao {
		if err := c.validarChave(v.Chave); err != nil {
			return fiscal.Retorno{}, err
		}
	}
	if tipo == "110112" {
		if err := c.validarChave(v.ChaveSubstituta); err != nil {
			return fiscal.Retorno{}, fmt.Errorf("chave da NFC-e substituta: %w", err)
		}
		if c.cfg.Modelo != 65 || v.Chave == v.ChaveSubstituta || v.Chave[6:20] != v.ChaveSubstituta[6:20] ||
			v.Chave[34] != '1' || v.ChaveSubstituta[34] != '9' {
			return fiscal.Retorno{}, fmt.Errorf("chave da NFC-e substituta incompatível com a nota original")
		}
	}
	if !cnpjNFe(v.CNPJ) || (!manifestacao && v.CNPJ != v.Chave[6:20]) {
		return fiscal.Retorno{}, fmt.Errorf("CNPJ do evento difere do emitente")
	}
	if v.Sequencia < 1 || v.Sequencia > 20 || (cancelamento && v.Sequencia != 1) || v.Data.IsZero() {
		return fiscal.Retorno{}, fmt.Errorf("sequência ou data do evento inválida")
	}
	textoEvento := v.Justificativa
	if tipo == "110110" {
		textoEvento = v.Correcao
	}
	if l := utf8.RuneCountInString(textoEvento); (!manifestacao && !vinculo && (l < 15 || l > 1000)) || ((cancelamento || tipo == "210240") && (l < 15 || l > 255)) {
		return fiscal.Retorno{}, fmt.Errorf("texto do evento fora do tamanho permitido")
	}
	if cancelamento && !br.DigitosExatos(v.Protocolo, 15) {
		return fiscal.Retorno{}, fmt.Errorf("protocolo de autorização inválido")
	}
	if vinculo {
		if err := c.validarEventoVinculo(v, tipo); err != nil {
			return fiscal.Retorno{}, err
		}
	}
	d := requisicao("evento")
	d.Root().SelectAttr("versao").Value = "1.00"
	inf := d.Root().CreateElement("infEvento")
	inf.CreateAttr("Id", fmt.Sprintf("ID%s%s%02d", tipo, v.Chave, v.Sequencia))
	orgao := br.CodigoUF(c.cfg.UF)
	if manifestacao {
		orgao = "91"
	}
	tag(inf, "cOrgao", orgao)
	numero(inf, "tpAmb", int(c.cfg.Ambiente))
	tag(inf, "CNPJ", v.CNPJ)
	tag(inf, "chNFe", v.Chave)
	tag(inf, "dhEvento", v.Data.Format(time.RFC3339))
	tag(inf, "tpEvento", tipo)
	numero(inf, "nSeqEvento", v.Sequencia)
	tag(inf, "verEvento", "1.00")
	det := inf.CreateElement("detEvento")
	det.CreateAttr("versao", "1.00")
	if manifestacao {
		tag(det, "descEvento", map[string]string{"210210": "Ciencia da Operacao", "210200": "Confirmacao da Operacao", "210220": "Desconhecimento da Operacao", "210240": "Operacao nao Realizada"}[tipo])
		if tipo == "210240" {
			tag(det, "xJust", v.Justificativa)
		}
	} else if tipo == "110300" {
		tag(det, "descEvento", "Vinculacao Pagamento")
		tag(det, "cOrgaoAutor", orgao)
		tag(det, "tpAutor", "1")
		tag(det, "verAplic", "Nitrous-1.0")
		tag(det, "nProt", v.Protocolo)
		g := det.CreateElement("gPgto")
		g.CreateAttr("idTransacao", v.Vinculo.IDTransacao)
		tag(g, "tpMeioPgto", v.Vinculo.Meio)
		tag(g, "CNPJReceb", v.Vinculo.CNPJReceb)
		tag(g, "CNPJBasePSP", v.Vinculo.CNPJBasePSP)
	} else if tipo == "110001" {
		tag(det, "descEvento", "Cancelamento de Evento")
		tag(det, "cOrgaoAutor", orgao)
		tag(det, "verAplic", "Nitrous-1.0")
		tag(det, "tpEventoAut", v.TipoEventoAlvo)
		tag(det, "nProtEvento", v.ProtocoloEvento)
	} else if cancelamento {
		if tipo == "110112" {
			tag(det, "descEvento", "Cancelamento por substituicao")
			tag(det, "cOrgaoAutor", orgao)
			tag(det, "tpAutor", "1")
			tag(det, "verAplic", "Nitrous-1.0")
		} else {
			tag(det, "descEvento", "Cancelamento")
		}
		tag(det, "nProt", v.Protocolo)
		tag(det, "xJust", v.Justificativa)
		if tipo == "110112" {
			tag(det, "chNFeRef", v.ChaveSubstituta)
		}
	} else {
		tag(det, "descEvento", "Carta de Correcao")
		tag(det, "xCorrecao", v.Correcao)
		tag(det, "xCondUso", condicaoCCe)
	}
	b, _ := d.WriteToBytes()
	b, err := c.cfg.Certificado.Assinar(b, "infEvento")
	if err != nil {
		return fiscal.Retorno{}, err
	}
	d = etree.NewDocument()
	if err = d.ReadFromBytes(b); err != nil {
		return fiscal.Retorno{}, err
	}
	env := requisicao("envEvento")
	env.Root().SelectAttr("versao").Value = "1.00"
	tag(env.Root(), "idLote", "1")
	env.Root().AddChild(d.Root().Copy())
	b, _ = env.WriteToBytes()
	servico := "Evento"
	if manifestacao {
		servico = "Manifestacao"
	}
	e, raw, err := c.enviar(ctx, servico, b)
	if err != nil {
		return fiscal.Retorno{}, err
	}
	infRet := find(e, "infEvento")
	r, err := retorno(infRet, raw)
	if err == nil && ((manifestacao && (r.CStat == 135 || r.CStat == 136)) || (tipo == "110112" && (r.CStat == 135 || r.CStat == 155)) || (vinculo && (r.CStat == 135 || r.CStat == 136))) && ((tipo == "110112" && !br.DigitosExatos(r.Protocolo, 15)) || r.Chave != v.Chave || texto(infRet, "tpEvento") != tipo || texto(infRet, "nSeqEvento") != strconv.Itoa(v.Sequencia)) {
		return fiscal.Retorno{}, fmt.Errorf("resposta da SEFAZ incompatível com o evento enviado")
	}
	return r, err
}
func (c *Cliente) Inutilizar(ctx context.Context, v fiscal.Inutilizacao) (fiscal.Retorno, error) {
	if !cnpjNFe(v.CNPJ) || v.Ano < 0 || v.Ano > 99 || v.Modelo != c.cfg.Modelo || v.Serie < 0 || v.Serie > 999 || v.NumeroInicial < 1 || v.NumeroFinal < v.NumeroInicial || v.NumeroFinal > 999999999 || utf8.RuneCountInString(v.Justificativa) < 15 || utf8.RuneCountInString(v.Justificativa) > 255 {
		return fiscal.Retorno{}, fmt.Errorf("dados de inutilização inválidos; ano deve ter dois dígitos")
	}
	d := requisicao("inutNFe")
	inf := d.Root().CreateElement("infInut")
	inf.CreateAttr("Id", fmt.Sprintf("ID%s%02d%s%02d%03d%09d%09d", br.CodigoUF(c.cfg.UF), v.Ano, v.CNPJ, v.Modelo, v.Serie, v.NumeroInicial, v.NumeroFinal))
	numero(inf, "tpAmb", int(c.cfg.Ambiente))
	tag(inf, "xServ", "INUTILIZAR")
	tag(inf, "cUF", br.CodigoUF(c.cfg.UF))
	tag(inf, "ano", fmt.Sprintf("%02d", v.Ano))
	tag(inf, "CNPJ", v.CNPJ)
	numero(inf, "mod", v.Modelo)
	numero(inf, "serie", v.Serie)
	tag(inf, "nNFIni", strconv.Itoa(v.NumeroInicial))
	tag(inf, "nNFFin", strconv.Itoa(v.NumeroFinal))
	tag(inf, "xJust", v.Justificativa)
	b, _ := d.WriteToBytes()
	b, err := c.cfg.Certificado.Assinar(b, "infInut")
	if err != nil {
		return fiscal.Retorno{}, err
	}
	e, raw, err := c.enviar(ctx, "Inutilizacao", b)
	if err != nil {
		return fiscal.Retorno{}, err
	}
	return retorno(find(e, "infInut"), raw)
}

func (c *Cliente) Manifestar(ctx context.Context, v fiscal.Evento, tipo string) (fiscal.Retorno, error) {
	switch tipo {
	case "210210", "210200", "210220", "210240":
	default:
		return fiscal.Retorno{}, fmt.Errorf("manifestação inválida")
	}
	return c.evento(ctx, v, tipo)
}

// validarEventoVinculo confere os dados do 110300 e do 110001 antes de assinar e enviar. As regras 1273 e 1274 da NT 2026.006 vêm de
// fiscal.ValidarVinculosPagamento; a 466 (tipo de autor incompatível) não ocorre porque o motor sempre envia tpAutor 1.
func (c *Cliente) validarEventoVinculo(v fiscal.Evento, tipo string) error {
	if tipo == "110300" {
		if v.Vinculo == nil {
			return fmt.Errorf("transação de pagamento ausente no evento de vínculo")
		}
		if !br.DigitosExatos(v.Protocolo, 15) {
			return fmt.Errorf("protocolo de autorização inválido")
		}
		if erros := fiscal.ValidarVinculosPagamento([]fiscal.PagamentoVinculado{{NPag: 1, IDTransacao: v.Vinculo.IDTransacao, Meio: v.Vinculo.Meio, CNPJReceb: v.Vinculo.CNPJReceb, CNPJBasePSP: v.Vinculo.CNPJBasePSP}}); len(erros) > 0 {
			return fmt.Errorf("vínculo de pagamento inválido: %s", erros[0])
		}
		return nil
	}
	if v.TipoEventoAlvo != "110300" {
		return fmt.Errorf("tipo do evento a cancelar não suportado")
	}
	if l := len(v.ProtocoloEvento); !br.DigitosExatos(v.ProtocoloEvento, 15) && !(l == 17 && br.DigitosExatos(v.ProtocoloEvento, 17)) {
		return fmt.Errorf("protocolo do evento a cancelar inválido")
	}
	return nil
}

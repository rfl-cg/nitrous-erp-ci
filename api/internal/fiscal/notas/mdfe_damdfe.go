package notas

import (
	"bytes"
	"cmp"
	"context"
	"fmt"
	"strings"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"nitrous/api/internal/fiscal/sefaz"
	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/br"
	"nitrous/api/internal/platform/perms"
	"nitrous/api/internal/platform/qr"
)

// DAMDFE: Documento Auxiliar do MDF-e (MOC 3.00b, Anexo II), em A4 retrato. Usa o mesmo toolkit do DANFE (paginaDanfe: campos, seção,
// código de barras Code 128 da chave, marca d'água) e o gerador de QR Code da plataforma; o QR é o do próprio MDF-e (§9.2.1).

type damdfe struct {
	Doc      MDFeDocumento
	Emitente FiscalConfig
	Veiculo  MDFeVeiculo
	Itens    []MDFeItem
}

func (s *Service) damdfeDe(ctx context.Context, tx pgx.Tx, id uuid.UUID) (damdfe, error) {
	d, err := s.lerMDFe(ctx, tx, id)
	if err != nil {
		return damdfe{}, err
	}
	if d.Chave == "" {
		return damdfe{}, apperr.Conflict("Este MDF-e ainda não tem chave de acesso.")
	}
	cfg, err := lerConfig(ctx, tx, d.LojaID, false)
	if err != nil {
		return damdfe{}, err
	}
	return damdfe{Doc: d, Emitente: cfg, Itens: d.Itens}, nil
}

func rotuloStatusMDFe(d MDFeDocumento) (faixa, marca string) {
	marca = "HOMOLOGAÇÃO"
	switch {
	case d.Simulado:
		marca = "SIMULAÇÃO"
	case d.Status == "cancelado":
		marca = "MDF-e CANCELADO"
	case d.Status == "rejeitado" || d.Status == "pendente":
		marca = "NÃO AUTORIZADO"
	}
	switch d.Status {
	case "cancelado":
		faixa = "MDF-e CANCELADO - SEM VALOR FISCAL"
	case "pendente":
		faixa = "AGUARDANDO A AUTORIZAÇÃO DA SEFAZ - SEM VALOR FISCAL"
	case "rejeitado":
		faixa = "MDF-e REJEITADO - SEM VALOR FISCAL"
	default:
		faixa = "EMITIDO EM AMBIENTE DE HOMOLOGAÇÃO - SEM VALOR FISCAL"
	}
	if d.Simulado {
		faixa = "SIMULAÇÃO - SEM VALOR FISCAL"
	}
	return
}

func renderizarDAMDFE(m damdfe) ([]byte, error) {
	d := m.Doc
	matriz, err := qr.Gerar(sefaz.QRCodeMDFe(d.Chave, 2))
	if err != nil {
		return nil, fmt.Errorf("QR do MDF-e: %w", err)
	}
	p := novoPDF("Helvetica")
	p.AddPage()
	y := float64(margemDanfe)
	faixa, marca := rotuloStatusMDFe(d)
	p.SetTextColor(217, 217, 217)
	p.SetFont("Helvetica", "B", 41)
	w := p.GetStringWidth(p.cod(marca))
	p.TransformBegin()
	p.TransformRotate(34, 105, 149)
	p.Text(105-w/2, 149, p.cod(marca))
	p.TransformEnd()
	p.SetTextColor(0, 0, 0)
	y = p.bloco(5, y, 200, 4, 8.5, "B", "C", faixa) + 1

	e := m.Emitente
	ye := p.bloco(5, y+1, 85, 4, 9, "B", "L", cmp.Or(e.Fantasia, e.RazaoSocial))
	ye = p.bloco(5, ye, 85, 3.6, 8, "", "L", e.RazaoSocial)
	ye = p.bloco(5, ye, 85, 3.2, 7, "", "L", strings.TrimSpace(fmt.Sprintf("%s, %s %s - %s - %s/%s", e.Logradouro, e.Numero, e.Complemento, e.Bairro, e.Cidade, e.UF)))
	ye = p.bloco(5, ye, 85, 3.2, 7, "", "L", "CNPJ "+e.CNPJ+" · IE "+e.IE)
	p.bloco(90, y+1, 55, 5, 12, "B", "C", "DAMDFE")
	p.bloco(90, y+7, 55, 3, 7, "", "C", "Documento Auxiliar do Manifesto Eletrônico de Documentos Fiscais")
	p.bloco(90, y+15, 55, 4, 9, "B", "C", fmt.Sprintf("Modelo 58 · Série %d · Nº %09d", d.Serie, d.Numero))
	p.bloco(90, y+20, 55, 3.4, 7.5, "", "C", "Modal rodoviário · "+dataPDF(d.Emissao))
	h := max(32, ye-y+1)
	p.Rect(5, y, 85, h, "D")
	p.Rect(90, y, 55, h, "D")
	p.Rect(145, y, 60, h, "D")
	lado := 28.0
	mod := lado / float64(len(matriz)+8)
	p.SetFillColor(0, 0, 0)
	for i, fila := range matriz {
		for j, v := range fila {
			if v {
				p.Rect(147+float64(j+4)*mod, y+2+float64(i+4)*mod, mod, mod, "F")
			}
		}
	}
	p.bloco(176, y+4, 28, 3.4, 6.5, "", "L", "Consulte pelo QR Code ou pela chave no portal do MDF-e (dfe-portal.svrs.rs.gov.br/mdfe)")
	y += h

	y = p.campos(y, campoDanfe{"Chave de acesso", agrupaChave(d.Chave), 140}, campoDanfe{"Protocolo de autorização de uso", strings.TrimSpace(d.Protocolo + "  " + dataOpcionalPDF(d.AutorizadoEm)), 60})
	p.barras(d.Chave, 55, y+1, 100)
	y += 16
	y = p.campos(y, campoDanfe{"UF de carregamento", d.UFInicio, 40}, campoDanfe{"UF de descarregamento", d.UFFim, 40}, campoDanfe{"Qtde de NF-e", fmt.Sprintf("%d", d.QtdNFe), 30},
		campoDanfe{"Peso total (kg)", br.Moeda(d.PesoKG), 45}, campoDanfe{"Valor total da carga (R$)", br.Moeda(d.ValorCarga), 45})
	y = p.secao(y, "Modal rodoviário")
	reb := strings.Join(d.Reboques, ", ")
	y = p.campos(y, campoDanfe{"Placa do veículo", d.Placa, 40}, campoDanfe{"Reboques", cmp.Or(reb, "-"), 80}, campoDanfe{"Lacres", cmp.Or(strings.Join(d.Lacres, ", "), "-"), 80})
	var conds []string
	for _, c := range d.Condutores {
		conds = append(conds, c.Nome+" (CPF "+c.CPF+")")
	}
	y = p.campos(y, campoDanfe{"Condutores", strings.Join(conds, " · "), 200})

	y = p.secao(y, "Documentos fiscais por município de descarregamento")
	muni := ""
	for _, it := range m.Itens {
		rotulo := it.Municipio + " - " + it.UF
		if rotulo != muni {
			if y > limiteDanfe-12 {
				p.AddPage()
				y = float64(margemDanfe)
			}
			y = p.bloco(5, y+0.5, 200, 3.8, 8, "B", "L", rotulo)
			muni = rotulo
		}
		if y > limiteDanfe-6 {
			p.AddPage()
			y = float64(margemDanfe)
		}
		y = p.bloco(8, y, 197, 3.4, 7.5, "", "L", "NF-e "+agrupaChave(it.Chave)+"   R$ "+br.Moeda(it.Valor))
	}
	if len(d.Eventos) > 0 {
		y = p.secao(y+1, "Eventos")
		for _, ev := range d.Eventos {
			if !ev.Aceito {
				continue
			}
			nome := map[string]string{"110111": "Cancelamento", "110112": "Encerramento", "110114": "Inclusão de condutor"}[ev.Tipo]
			if y > limiteDanfe-6 {
				p.AddPage()
				y = float64(margemDanfe)
			}
			y = p.bloco(8, y, 197, 3.4, 7.5, "", "L", nome+" · protocolo "+ev.Protocolo+" · "+ev.CriadoEm.In(fusoUF(m.Emitente.UF)).Format("02/01/2006 15:04"))
		}
	}
	var b bytes.Buffer
	if err := p.Output(&b); err != nil {
		return nil, err
	}
	return b.Bytes(), nil
}

// DAMDFE devolve o PDF do manifesto (mesma permissão e mesmas lojas da consulta).
func (s *Service) DAMDFE(ctx context.Context, id uuid.UUID) (ArquivoDanfe, error) {
	if err := perms.Require(ctx, "fiscal.mdfe.ver"); err != nil {
		return ArquivoDanfe{}, err
	}
	var m damdfe
	if err := s.db.Tx(ctx, func(tx pgx.Tx) (e error) { m, e = s.damdfeDe(ctx, tx, id); return }); err != nil {
		return ArquivoDanfe{}, err
	}
	b, err := renderizarDAMDFE(m)
	if err != nil {
		return ArquivoDanfe{}, fmt.Errorf("gerar PDF do DAMDFE: %w", err)
	}
	return ArquivoDanfe{Nome: m.Doc.Chave + "-damdfe.pdf", Dados: b}, nil
}

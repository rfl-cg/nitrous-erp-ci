package danfse

import (
	"bytes"
	"html/template"
)

// O HTML não leva script nem atributo on*=: o documento abre num blob: que herda a CSP do app (sem script inline). O botão
// Imprimir é ligado pelo app que abre a aba (apps/web/src/pages/fiscal/nfse/comum.tsx, abrirDANFSe).
//
// Uma página A4: @page com margem de 6 mm, grade de 6 colunas e fonte pequena na impressão; descrição e informações complementares
// já saem truncadas pelos limites da NT 008 (1.300 e 2.000 caracteres), e o pior caso cabe (testado no E2E). O documento NÃO tem
// altura fixa nem corta o excesso: se um dia passar de uma folha, o teste de uma página falha em vez de perder conteúdo calado.
// Animação nenhuma; a marca d'água é estática (transform e opacity).
var tmpl = template.Must(template.New("danfse").Parse(`<!doctype html>
<html lang="pt-BR"><head><meta charset="utf-8"><meta name="viewport" content="width=device-width,initial-scale=1">
<title>DANFSe {{.Numero}}</title>
<style>
@page{size:A4;margin:6mm}
*{box-sizing:border-box}
body{font:11px/1.35 system-ui,Segoe UI,Arial,sans-serif;color:#111;margin:0;padding:16px;background:#f3f3f3;-webkit-print-color-adjust:exact;print-color-adjust:exact}
.bar{max-width:210mm;margin:0 auto 10px;display:flex;justify-content:flex-end}
.bar button{font:inherit;font-size:14px;min-height:44px;padding:6px 18px;border:1px solid #222;background:#fff;border-radius:6px;cursor:pointer}
.doc{position:relative;max-width:210mm;margin:0 auto;background:#fff;border:1px solid #222;overflow:hidden}
.marca{position:absolute;left:0;right:0;top:50%;text-align:center;font-weight:800;letter-spacing:.04em;font-size:min(11vw,64px);line-height:1;white-space:nowrap;transform:translateY(-50%) rotate(-35deg);opacity:.16;pointer-events:none;z-index:2}
.marca.cancelada{color:#b00020}.marca.substituida{color:#b25b00}.marca.homolog{color:#444}
.cab{display:flex;justify-content:space-between;align-items:center;gap:10px;padding:8px 10px;border-bottom:1px solid #222}
.cab h1{font-size:15px;margin:0}.cab .sub{font-size:10px;color:#444}
.cab .qr{display:flex;align-items:center;gap:8px;max-width:48%}.cab .qr a{flex:none;display:block}.cab .qr svg{display:block;width:22mm;height:22mm}
.cab .qr p{margin:0;font-size:8.5px;line-height:1.25;color:#333}
.homolog-aviso{color:#c00000;font-weight:800;font-size:12px;margin-top:2px}
.aviso{background:#fff3cd;border-bottom:1px solid #b58900;padding:5px 10px;font-weight:600;text-align:center}
.sec{padding:5px 10px;border-bottom:1px solid #999}.sec:last-child{border-bottom:0}
.sec h2{font-size:9px;text-transform:uppercase;letter-spacing:.06em;margin:0 0 3px;color:#333}
.g{display:grid;grid-template-columns:repeat(4,1fr);gap:3px 10px}
.g .s2{grid-column:span 2}.g .s3{grid-column:span 3}.g .s4{grid-column:span 4}
.g span{display:block;font-size:8px;color:#555;line-height:1.2}.g b{font-weight:600;font-variant-numeric:tabular-nums;word-break:break-word}
.msg{font-weight:600;color:#333;font-size:10px}
.desc{white-space:pre-wrap;font-weight:400!important}
.logo{max-width:150px;max-height:56px;object-fit:contain;display:block;margin-bottom:4px}
.rod{font-size:9.5px;white-space:pre-wrap;word-break:break-word}
@media screen and (max-width:700px){
body{padding:8px;font-size:13px}.cab{flex-direction:column;align-items:flex-start}.cab .qr{max-width:100%}
.g{grid-template-columns:repeat(2,1fr)}.g .s3,.g .s4{grid-column:span 2}.g span{font-size:11px}
.marca{font-size:11vw}
}
@media print{
body{padding:0;background:#fff;font-size:8.5px;line-height:1.2}.bar{display:none}
.doc{max-width:none;width:100%;border:1px solid #000;break-inside:avoid;page-break-inside:avoid}
.cab{padding:5px 8px}.cab h1{font-size:13px}.cab .sub{font-size:8.5px}.cab .qr{max-width:50%!important}.cab{flex-direction:row!important;align-items:center!important}
.sec{padding:3px 8px}.sec h2{font-size:8px;margin-bottom:2px}
.g{grid-template-columns:repeat(6,1fr)!important;gap:1px 8px}.g .s2{grid-column:span 2!important}.g .s3{grid-column:span 3!important}.g .s4{grid-column:span 6!important}
.g span{font-size:6.5px!important;line-height:1.15}.rod{font-size:8px}
.marca{font-size:64px}
}
</style></head><body>
<div class="bar"><button type="button">Imprimir</button></div>
<div class="doc">{{if .Marca}}<div class="marca {{.MarcaClasse}}" aria-hidden="true">{{.Marca}}</div>{{end}}
{{if .AvisoSimulada}}<div class="aviso">{{.AvisoSimulada}}</div>{{end}}
<div class="cab"><div>{{if .Logo}}<img class="logo" src="{{.Logo}}" alt="Logomarca da empresa">{{end}}<h1>DANFSe v1.02</h1><div class="sub">Documento Auxiliar da NFS-e</div>
<div class="sub">Município emissor: {{.Municipio}}{{if ne .Ambiente "-"}} · {{.Ambiente}}{{end}}</div>
{{if .AvisoHomolog}}<div class="homolog-aviso">{{.AvisoHomolog}}</div>{{end}}</div>
{{if .QR}}<div class="qr"><a href="{{.QRURL}}" rel="noopener" aria-label="Consulta pública da NFS-e">{{.QR}}</a><p>A autenticidade desta NFS-e pode ser verificada pela leitura deste código QR ou pela consulta da chave de acesso no portal nacional da NFS-e (www.nfse.gov.br/consultapublica).</p></div>{{end}}</div>
<div class="sec"><div class="g">{{range .Acesso}}<div class="{{.Cls}}"><span>{{.Rotulo}}</span><b>{{.Valor}}</b></div>{{end}}</div></div>
{{range .Partes}}<div class="sec"><h2>{{.Titulo}}</h2>{{if .Mensagem}}<div class="msg">{{.Mensagem}}</div>{{else}}<div class="g">{{range .Campos}}<div class="{{.Cls}}"><span>{{.Rotulo}}</span><b>{{.Valor}}</b></div>{{end}}</div>{{end}}</div>
{{end}}<div class="sec"><h2>Serviço prestado</h2><div class="g">{{range .Servico}}<div class="{{.Cls}}"><span>{{.Rotulo}}</span><b{{if eq .Larg 4}} class="desc"{{end}}>{{.Valor}}</b></div>{{end}}</div></div>
<div class="sec"><h2>{{.Municipal.Titulo}}</h2>{{if .Municipal.Mensagem}}<div class="msg">{{.Municipal.Mensagem}}</div>{{else}}<div class="g">{{range .Municipal.Campos}}<div class="{{.Cls}}"><span>{{.Rotulo}}</span><b>{{.Valor}}</b></div>{{end}}</div>{{end}}</div>
<div class="sec"><h2>{{.Federal.Titulo}}</h2><div class="g">{{range .Federal.Campos}}<div class="{{.Cls}}"><span>{{.Rotulo}}</span><b>{{.Valor}}</b></div>{{end}}</div></div>
{{with .IBSCBS}}<div class="sec"><h2>{{.Titulo}}</h2><div class="g">{{range .Campos}}<div class="{{.Cls}}"><span>{{.Rotulo}}</span><b>{{.Valor}}</b></div>{{end}}</div></div>
{{end}}<div class="sec"><h2>Valor total da NFS-e</h2><div class="g">{{range .Totais}}<div class="{{.Cls}}"><span>{{.Rotulo}}</span><b>{{.Valor}}</b></div>{{end}}</div></div>
<div class="sec"><h2>Informações complementares</h2><div class="rod">{{.InfoCompl}}</div></div>
</div></body></html>`))

// HTML renderiza o documento.
func (d *Documento) HTML() ([]byte, error) {
	var b bytes.Buffer
	if err := tmpl.Execute(&b, d); err != nil {
		return nil, err
	}
	return b.Bytes(), nil
}

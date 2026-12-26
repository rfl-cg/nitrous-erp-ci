package iaresumo

import (
	"fmt"
	"html"
	"nitrous/api/internal/platform/br"
	"strings"

	"nitrous/api/internal/platform/mail"
	"nitrous/api/internal/platform/texto"
)

// montarEmail escreve o e-mail do resumo: texto puro e HTML simples. Tudo que vem de cadastros é escapado; os links levam ao app, sem dados na URL.
func (s *Service) montarEmail(para, nome, dia string, c conteudo, comIA bool) mail.Msg {
	d, _ := br.DataISO(dia)
	data := d.Format("02/01")
	assunto := fmt.Sprintf("Nitrous · Resumo de %s: %s", data, texto.Plural(len(c.Itens), "assunto pede atenção", "assuntos pedem atenção"))
	link := strings.TrimRight(s.appURL, "/") + "/"
	var txt, h strings.Builder
	txt.WriteString(c.Saudacao + "\n" + c.Intro + "\n\n")
	h.WriteString(`<main style="max-width:560px;margin:auto;padding:24px;font-family:Arial,sans-serif;color:#172333"><strong>Nitrous ERP</strong><h1 style="font-size:20px">` +
		html.EscapeString(c.Saudacao) + `</h1><p>` + html.EscapeString(c.Intro) + `</p>`)
	for _, it := range c.Itens {
		txt.WriteString(fmt.Sprintf("%s: %s\n%s\n", it.Titulo, it.Valor, it.Texto))
		h.WriteString(`<div style="border-top:1px solid #e3e8ef;padding:10px 0"><b>` + html.EscapeString(it.Titulo) + `</b> · <b>` + html.EscapeString(it.Valor) + `</b><br><span>` + html.EscapeString(it.Texto) + `</span>`)
		if it.Destaque != "" {
			txt.WriteString(it.Destaque + "\n")
			h.WriteString(`<br><small style="color:#5b6877">` + html.EscapeString(it.Destaque) + `</small>`)
		}
		txt.WriteString("\n")
		h.WriteString(`</div>`)
	}
	fim := rodape(comIA) + " Para alterar o horário ou cancelar o recebimento:  Configurações › Resumo diário."
	txt.WriteString("Abrir o Nitrous: " + link + "\n\n" + fim + "\n")
	h.WriteString(`<p><a style="display:inline-block;background:#156348;color:white;padding:12px 18px;border-radius:8px;text-decoration:none" href="` + html.EscapeString(link) + `">Abrir o resumo no Nitrous</a></p><p style="color:#5b6877;font-size:12px">` + html.EscapeString(fim) + `</p></main>`)
	return mail.Msg{Aviso: true, Para: para, Assunto: assunto, Corpo: txt.String(), HTML: h.String()}
}

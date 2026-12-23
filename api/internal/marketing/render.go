package marketing

import (
	"context"
	"fmt"
	"html/template"
	"net/url"
	"regexp"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"nitrous/api/internal/platform/authctx"
	"nitrous/api/internal/platform/br"
	"nitrous/api/internal/platform/linkpublico"
	"nitrous/api/internal/platform/mail"
)

type blocoRender struct {
	Tipo, Texto, URL, Alt string
	Rico                  template.HTML
	Linhas                [][]produtoCampanhaRender
}
type campanhaRender struct {
	PreCabecalho, Empresa, Endereco, Motivo, Descadastro, Navegador string
	Blocos                                                          []blocoRender
}

var modeloCampanha = template.Must(template.New("campanha").Parse(`<!doctype html>
<html lang="pt-BR"><head><meta charset="utf-8"><meta name="viewport" content="width=device-width, initial-scale=1"></head>
<body style="margin:0;background:#f4f4f5;color:#18181b;font:16px Arial,sans-serif">
<span style="display:none;max-height:0;overflow:hidden">{{.PreCabecalho}}</span>
<table role="presentation" width="100%" cellspacing="0" cellpadding="0"><tr><td align="center">
<table role="presentation" width="100%" cellspacing="0" cellpadding="0" style="max-width:600px;background:#fff"><tr><td style="padding:24px">
{{range .Blocos}}
{{if eq .Tipo "titulo"}}<h1 style="margin:0 0 16px">{{.Texto}}</h1>
{{else if eq .Tipo "texto"}}<p style="white-space:pre-wrap">{{.Rico}}</p>
{{else if or (eq .Tipo "imagem") (eq .Tipo "logo")}}<img src="{{.URL}}" alt="{{.Alt}}" style="display:block;max-width:100%;height:auto">
{{else if eq .Tipo "botao"}}<p style="text-align:center">{{if .URL}}<a style="background:#0f6b63;color:#fff;padding:12px 22px;border-radius:6px" href="{{.URL}}">{{.Texto}}</a>{{else}}{{.Texto}}{{end}}</p>
{{else if eq .Tipo "produtos"}}<table role="presentation" width="100%" cellpadding="8" cellspacing="4">
{{range .Linhas}}<tr>{{range .}}<td style="border:1px solid #e6e2da;vertical-align:top">
{{if .Link}}<a href="{{.Link}}">{{.Nome}}</a>{{else}}{{.Nome}}{{end}}<br>
{{if .De}}<del>R$ {{.De}}</del> {{end}}<strong>R$ {{.Por}}</strong>
</td>{{end}}</tr>{{end}}</table>
{{else if eq .Tipo "divisor"}}<hr style="border:0;border-top:1px solid #d4d4d8">
{{else}}<div style="height:24px"></div>{{end}}
{{end}}
<hr style="border:0;border-top:1px solid #d4d4d8">
<p>{{.Empresa}}<br>{{.Endereco}}</p><p>{{.Motivo}}</p>
{{if .Descadastro}}<p><a href="{{.Descadastro}}">Não quero mais receber</a>{{if .Navegador}} · <a href="{{.Navegador}}">Ver no navegador</a>{{end}}</p>{{end}}
</td></tr></table></td></tr></table></body></html>`))

func (s *Service) renderCampanha(ctx context.Context, tx pgx.Tx, c CampanhaMarketing, nome string, consentimento *time.Time, descadastro, pagina, navegador string) (mail.Msg, error) {
	var r campanhaRender
	var telefone string
	var logo bool
	r.PreCabecalho, r.Descadastro, r.Navegador = c.PreCabecalho, pagina, navegador
	err := tx.QueryRow(ctx, `SELECT coalesce(nullif(l.razao_social,''),l.nome),
		concat_ws(', ',nullif(f.logradouro,''),nullif(f.numero,''),nullif(f.bairro,''),nullif(f.cidade,''),nullif(f.uf,'')),
		`+br.SQLCelularOuTelefone("f.celular", "f.telefone")+`,l.logo_id IS NOT NULL
		FROM lojas l LEFT JOIN fiscal_lojas f ON f.loja_id=l.id WHERE l.id=$1`, c.LojaID).Scan(&r.Empresa, &r.Endereco, &telefone, &logo)
	if err != nil {
		return mail.Msg{}, err
	}
	if consentimento != nil {
		r.Motivo = "Você aceitou receber promoções em " + br.DataBRDe(*consentimento) + "."
	}
	dias, err := linkpublico.Dias(ctx, tx, linkpublico.Promocao)
	if err != nil {
		return mail.Msg{}, err
	}
	var campanha *uuid.UUID
	if c.ID != uuid.Nil {
		campanha = &c.ID
	}
	primeiro, _, _ := strings.Cut(strings.TrimSpace(nome), " ")
	whatsapp := func(mensagem string) string {
		if telefone = br.NumeroWhatsApp(telefone); telefone != "" {
			return "https://wa.me/" + telefone + "?text=" + url.QueryEscape(mensagem)
		}
		return ""
	}
	for _, b := range c.Blocos {
		texto := personalizarTexto(b.Texto, primeiro, b.Tipo == "texto")
		switch b.Tipo {
		case "produtos":
			grupo := blocoRender{Tipo: b.Tipo}
			colunas := max(1, b.Colunas)
			for _, id := range b.Produtos {
				p, err := produtoDaCampanha(ctx, tx, id, b, c.LojaID)
				if err == pgx.ErrNoRows {
					continue
				}
				if err != nil {
					return mail.Msg{}, err
				}
				p.Link = whatsapp("Olá! Gostaria de saber mais sobre " + p.Nome + ".")
				p.Por = br.Moeda(p.Por)
				if p.De != "" {
					p.De = br.Moeda(p.De)
				}
				n := len(grupo.Linhas)
				if n == 0 || len(grupo.Linhas[n-1]) >= colunas {
					grupo.Linhas = append(grupo.Linhas, []produtoCampanhaRender{})
				}
				n = len(grupo.Linhas)
				grupo.Linhas[n-1] = append(grupo.Linhas[n-1], p)
			}
			if len(grupo.Linhas) > 0 {
				r.Blocos = append(r.Blocos, grupo)
			}
		default:
			link := s.renovarImagem(authctx.Atual(ctx).TenantID, b.URL, campanha, dias)
			if b.Tipo == "botao" && link == "" {
				link = whatsapp("Olá! Gostaria de saber mais sobre " + c.Nome + ".")
			}
			if b.Tipo == "logo" && link == "" {
				if !logo {
					continue
				}
				p := authctx.Atual(ctx)
				link = s.urlPublica + "/v1/publico/marketing/logo/" + s.tokenMidia(p.TenantID, *c.LojaID, "logo", campanha, dias)
				b.Alt = r.Empresa
			}
			r.Blocos = append(r.Blocos, blocoRender{Tipo: b.Tipo, Texto: texto, URL: link, Alt: b.Alt, Rico: formatarTexto(b.Texto, primeiro)})
		}
	}
	var html, texto strings.Builder
	if err := modeloCampanha.Execute(&html, r); err != nil {
		return mail.Msg{}, err
	}
	for _, b := range r.Blocos {
		for _, linha := range b.Linhas {
			for _, p := range linha {
				fmt.Fprintln(&texto, p.Nome, "· R$", p.Por, p.Link)
			}
		}
		if b.Texto != "" || b.Alt != "" {
			fmt.Fprintln(&texto, b.Texto+b.Alt)
		}
		if b.URL != "" && b.Tipo != "imagem" && b.Tipo != "logo" {
			fmt.Fprintln(&texto, b.URL)
		}
	}
	fmt.Fprintln(&texto, r.Empresa, r.Endereco)
	if r.Motivo != "" {
		fmt.Fprintln(&texto, r.Motivo)
	}
	if descadastro != "" {
		fmt.Fprintln(&texto, "Não quero mais receber:", pagina)
		if navegador != "" {
			fmt.Fprintln(&texto, "Ver no navegador:", navegador)
		}
	}
	return mail.Msg{Assunto: c.Assunto, ReplyTo: c.ResponderPara, HTML: html.String(), Corpo: texto.String()}, nil
}

var marcasTexto = regexp.MustCompile(`(\*\*([^*\n]+)\*\*)|(\*([^*\n]+)\*)|\[([^\]\n]+)\]\((https?://[^ )\n]+)\)`)

// Os segmentos de URL preservam o destino original no HTML e na versão em texto.
func personalizarTexto(texto, primeiro string, rico bool) string {
	const marcador = "{{primeiro_nome}}"
	if !rico {
		return strings.ReplaceAll(texto, marcador, primeiro)
	}
	var out strings.Builder
	pos := 0
	for _, m := range marcasTexto.FindAllStringSubmatchIndex(texto, -1) {
		if m[12] < 0 {
			continue
		}
		out.WriteString(strings.ReplaceAll(texto[pos:m[12]], marcador, primeiro))
		out.WriteString(texto[m[12]:m[13]])
		pos = m[13]
	}
	out.WriteString(strings.ReplaceAll(texto[pos:], marcador, primeiro))
	return out.String()
}

func formatarTexto(texto, primeiro string) template.HTML {
	escapar := func(t string) string {
		return template.HTMLEscapeString(strings.ReplaceAll(t, "{{primeiro_nome}}", primeiro))
	}
	var out strings.Builder
	pos := 0
	for _, m := range marcasTexto.FindAllStringSubmatchIndex(texto, -1) {
		out.WriteString(escapar(texto[pos:m[0]]))
		switch {
		case m[4] >= 0:
			out.WriteString("<strong>" + escapar(texto[m[4]:m[5]]) + "</strong>")
		case m[8] >= 0:
			out.WriteString("<em>" + escapar(texto[m[8]:m[9]]) + "</em>")
		case m[10] >= 0:
			out.WriteString(`<a href="` + template.HTMLEscapeString(texto[m[12]:m[13]]) + `">` +
				escapar(texto[m[10]:m[11]]) + "</a>")
		}
		pos = m[1]
	}
	out.WriteString(escapar(texto[pos:]))
	return template.HTML(out.String())
}

package notas

import (
	"context"
	"fmt"
	"strings"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"nitrous/api/internal/fiscal"
	"nitrous/api/internal/fiscal/sefaz"
	"nitrous/api/internal/ibge"
	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/br"
	"nitrous/api/internal/platform/perms"
)

// X-39 (NT 2026.007 v1.11): locais de retirada e de entrega da NF-e com CNPJ/CPF e IE próprios (tabela nota_locais).
// Os dois grupos são opcionais; sem eles a nota sai como sempre saiu.

const (
	LocalRetirada = "retirada"
	LocalEntrega  = "entrega"
)

// NotaLocal é o local de retirada (diferente do emitente) ou de entrega (diferente do destinatário).
type NotaLocal struct {
	Documento       string `json:"documento" minLength:"11" maxLength:"18" doc:"CPF ou CNPJ do local (CNPJ numérico ou alfanumérico)"`
	Nome            string `json:"nome,omitempty" required:"false" maxLength:"60" doc:"Razão social ou nome do expedidor/recebedor (xNome)"`
	IE              string `json:"ie,omitempty" required:"false" maxLength:"18" doc:"Inscrição estadual do local, se tiver (2 a 14 números ou ISENTO); vazio não informa. Com CNPJ de contribuinte, a SEFAZ exige a IE ativa (NT 2026.007)"`
	Email           string `json:"email,omitempty" required:"false" maxLength:"60" doc:"E-mail do local"`
	CEP             string `json:"cep,omitempty" required:"false" doc:"CEP do local (8 números)"`
	Logradouro      string `json:"logradouro,omitempty" required:"false" maxLength:"120" doc:"Rua, avenida etc. do local"`
	Numero          string `json:"numero,omitempty" required:"false" maxLength:"20" doc:"Número do endereço do local"`
	Complemento     string `json:"complemento,omitempty" required:"false" maxLength:"60" doc:"Complemento do endereço do local"`
	Bairro          string `json:"bairro,omitempty" required:"false" maxLength:"120" doc:"Bairro do local"`
	Cidade          string `json:"cidade,omitempty" required:"false" maxLength:"120" doc:"Cidade do local"`
	CodigoMunicipio string `json:"codigo_municipio,omitempty" required:"false" doc:"Código IBGE do município (7 números); vazio: identificado pelo nome da cidade e UF"`
	UF              string `json:"uf,omitempty" required:"false" doc:"Sigla do estado do local (2 letras)"`
	Telefone        string `json:"telefone,omitempty" required:"false" maxLength:"30" doc:"Telefone do local, somente números"`
}

// normalizarLocal limpa e confere o local na gravação do rascunho (a validação completa vem na emissão, em fiscal.ValidarNota).
func normalizarLocal(f apperr.Fields, campo string, l *NotaLocal, modelo int) *NotaLocal {
	if l == nil {
		return nil
	}
	out := *l
	if modelo != NFe {
		f.Add(campo, "Os locais de retirada e de entrega só valem na NF-e.")
		return &out
	}
	out.Documento = br.Doc(out.Documento)
	if !fiscal.DocumentoLocalValido(out.Documento) {
		f.Add(campo+".documento", "Informe um CPF ou CNPJ válido para o local.")
	}
	out.Nome, out.Email = strings.TrimSpace(out.Nome), strings.TrimSpace(out.Email)
	out.IE = strings.ToUpper(strings.NewReplacer(".", "", "-", "", "/", "", " ", "").Replace(out.IE))
	if out.IE != "" && !reIE.MatchString(out.IE) {
		f.Add(campo+".ie", "A inscrição estadual deve ter de 2 a 14 números ou ser ISENTO.")
	}
	out.UF = strings.ToUpper(strings.TrimSpace(out.UF))
	out.CEP, out.CodigoMunicipio = br.Digits(out.CEP), br.Digits(out.CodigoMunicipio)
	if out.CodigoMunicipio == "" {
		out.CodigoMunicipio = ibge.Preencher(out.UF, out.Cidade)
	}
	if out.UF == "" || !br.UFValida(out.UF) {
		f.Add(campo+".uf", "Informe o estado do local.")
	}
	if len(out.CodigoMunicipio) != 7 {
		f.Add(campo+".codigo_municipio", "Escolha o município do local (código IBGE de 7 números).")
	}
	for k, v := range map[string]string{"logradouro": out.Logradouro, "numero": out.Numero, "bairro": out.Bairro} {
		if strings.TrimSpace(v) == "" {
			f.Add(campo+"."+k, "Complete o endereço do local.")
		}
	}
	return &out
}

// paraLocalFiscal converte o local gravado no tipo do motor (campos limpos nos limites do XSD).
func (l *NotaLocal) paraLocalFiscal() *fiscal.LocalNota {
	if l == nil {
		return nil
	}
	num := limpa(l.Numero, 60)
	if num == "" {
		num = "S/N"
	}
	return &fiscal.LocalNota{Documento: br.Doc(l.Documento), Nome: limpa(l.Nome, 60), IE: digitosOuIsento(l.IE), Email: limpa(l.Email, 60),
		Endereco: fiscal.Endereco{Logradouro: limpa(l.Logradouro, 60), Numero: num, Complemento: limpa(l.Complemento, 60), Bairro: limpa(l.Bairro, 60),
			CodigoMunicipio: br.Digits(l.CodigoMunicipio), Municipio: limpa(l.Cidade, 60), UF: l.UF, CEP: br.Digits(l.CEP), Telefone: telefone(l.Telefone)}}
}

func digitosOuIsento(ie string) string {
	if strings.EqualFold(strings.TrimSpace(ie), "ISENTO") {
		return "ISENTO"
	}
	return br.Digits(ie)
}

// gravarLocais regrava os locais da nota (apaga e insere; nil = sem o grupo).
func gravarLocais(ctx context.Context, tx pgx.Tx, id uuid.UUID, retirada, entrega *NotaLocal) error {
	if _, err := tx.Exec(ctx, `DELETE FROM nota_locais WHERE nota_id = $1`, id); err != nil {
		return err
	}
	for _, p := range []struct {
		tipo string
		l    *NotaLocal
	}{{LocalRetirada, retirada}, {LocalEntrega, entrega}} { // retirada antes de entrega: a gravação não depende do ORDER BY da leitura (ROB-78)
		tipo, l := p.tipo, p.l
		if l == nil {
			continue
		}
		if _, err := tx.Exec(ctx, `INSERT INTO nota_locais (tenant_id, nota_id, tipo, documento, nome, ie, email, cep, logradouro, numero, complemento, bairro, cidade, codigo_municipio, uf, telefone)
			VALUES (app_tenant(), $1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15)`,
			id, tipo, l.Documento, l.Nome, l.IE, l.Email, l.CEP, l.Logradouro, l.Numero, l.Complemento, l.Bairro, l.Cidade, l.CodigoMunicipio, l.UF, l.Telefone); err != nil {
			return err
		}
	}
	return nil
}

// lerLocais preenche Retirada e Entrega da nota.
func lerLocais(ctx context.Context, tx pgx.Tx, n *NotaFiscal) error {
	rows, err := tx.Query(ctx, `SELECT tipo, documento, nome, ie, email, cep, logradouro, numero, complemento, bairro, cidade, codigo_municipio, uf, telefone FROM nota_locais WHERE nota_id = $1`, n.ID)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var tipo string
		var l NotaLocal
		if err := rows.Scan(&tipo, &l.Documento, &l.Nome, &l.IE, &l.Email, &l.CEP, &l.Logradouro, &l.Numero, &l.Complemento, &l.Bairro, &l.Cidade, &l.CodigoMunicipio, &l.UF, &l.Telefone); err != nil {
			return err
		}
		if tipo == LocalRetirada {
			n.Retirada = &l
		} else {
			n.Entrega = &l
		}
	}
	return rows.Err()
}

// ---------- Diagnóstico CCC/LCC ----------

type DiagnosticoLocaisInput struct {
	ID uuid.UUID `path:"id" doc:"NF-e"`
}

// DiagnosticoLocal é o resultado da conferência de um local no cadastro de contribuintes (CCC) da UF do local.
type DiagnosticoLocal struct {
	Tipo      string   `json:"tipo" enum:"retirada,entrega"`
	Documento string   `json:"documento" sensivel:"pessoal"`
	UF        string   `json:"uf"`
	CStat     int      `json:"cstat" doc:"cStat da consulta de cadastro"`
	Simulado  bool     `json:"simulado"`
	Situacao  string   `json:"situacao" doc:"ok, atencao ou indisponivel"`
	Mensagens []string `json:"mensagens" doc:"O que fazer, em português"`
}

type DiagnosticoLocais struct {
	Locais []DiagnosticoLocal `json:"locais"`
}

// diagnosticarLocal traduz o retorno da consulta de cadastro (a mesma de ConsultarCadastroSEFAZ) em orientação para o local, antes de
// a SEFAZ rejeitar por 942/165/167/168/169/171/173/175/176/177/183 a 186. Só orienta; a decisão fica com a SEFAZ (NT 2026.007).
func diagnosticarLocal(tipo string, l NotaLocal, ret sefaz.ConsultaCadastroRetorno, simulado bool) DiagnosticoLocal {
	rot := "retirada"
	if tipo == LocalEntrega {
		rot = "entrega"
	}
	d := DiagnosticoLocal{Tipo: tipo, Documento: l.Documento, UF: l.UF, CStat: ret.CStat, Simulado: simulado, Situacao: "ok", Mensagens: []string{}}
	aviso := func(f string, a ...any) {
		d.Situacao = "atencao"
		d.Mensagens = append(d.Mensagens, fmt.Sprintf(f, a...))
	}
	ehCNPJ := len(l.Documento) == 14
	switch ret.CStat {
	case 111, 112:
		var ativas []string
		achou := false
		for _, c := range ret.Inscricoes {
			if c.Situacao == "1" {
				ativas = append(ativas, c.IE)
			}
			if l.IE != "" && c.IE == l.IE {
				achou = true
				if c.Situacao != "1" {
					aviso("A inscrição estadual %s do local de %s está inativa (não habilitada) no CCC de %s: informe a IE ativa do local (%s).", l.IE, rot, l.UF, strings.Join(append([]string{}, ativas...), ", "))
				}
			}
		}
		switch {
		case l.IE == "" && len(ativas) > 0 && ehCNPJ:
			aviso("O CNPJ do local de %s tem inscrição estadual ativa em %s (%s) e a nota não informa a IE: informe a IE do local; caso contrário, a SEFAZ rejeita (NT 2026.007).", rot, l.UF, strings.Join(ativas, ", "))
		case l.IE != "" && l.IE != "ISENTO" && !achou:
			aviso("A inscrição estadual %s do local de %s não consta entre as do CNPJ no CCC de %s (%s). Confira o número.", l.IE, rot, l.UF, strings.Join(ativas, ", "))
		}
	case 259:
		if l.IE != "" && l.IE != "ISENTO" {
			aviso("O CNPJ do local de %s não tem cadastro de contribuinte em %s e a nota informa IE: remova a IE ou confira o CNPJ e a UF.", rot, l.UF)
		}
	case 261:
		aviso("A inscrição estadual do local de %s não foi encontrada em %s. Confira o número e a UF do endereço.", rot, l.UF)
	case 108, 109, 265:
		d.Situacao = "indisponivel"
		d.Mensagens = append(d.Mensagens, "A consulta de cadastro da UF do local está indisponível agora. Tente novamente mais tarde.")
	default:
		d.Situacao = "indisponivel"
		d.Mensagens = append(d.Mensagens, fmt.Sprintf("A SEFAZ não respondeu à consulta de cadastro do local (cStat %d).", ret.CStat))
	}
	if len(d.Mensagens) == 0 {
		d.Mensagens = append(d.Mensagens, "Documento e inscrição estadual do local conferem com o cadastro de contribuintes.")
	}
	return d
}

// DiagnosticarLocais consulta o cadastro (CCC) para cada local da NF-e e devolve o que fazer; não altera a nota. Reaproveita a
// consulta de cadastro da SEFAZ (consultarCadastro), com o certificado da loja da nota.
func (s *Service) DiagnosticarLocais(ctx context.Context, id uuid.UUID) (DiagnosticoLocais, error) {
	if err := perms.Require(ctx, "fiscal.notas.ver|fiscal.notas.criar|fiscal.notas.editar"); err != nil {
		return DiagnosticoLocais{}, err
	}
	var n NotaFiscal
	if err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		var err error
		n, err = s.lerNota(ctx, tx, id, NFe)
		return err
	}); err != nil {
		return DiagnosticoLocais{}, err
	}
	out := DiagnosticoLocais{Locais: []DiagnosticoLocal{}}
	for _, g := range []struct {
		tipo string
		l    *NotaLocal
	}{{LocalRetirada, n.Retirada}, {LocalEntrega, n.Entrega}} {
		if g.l == nil {
			continue
		}
		in := ConsultaCadastroFiscalInput{UF: g.l.UF, LojaID: n.LojaID}
		if len(g.l.Documento) == 14 {
			in.CNPJ = g.l.Documento
		} else if g.l.IE != "" && g.l.IE != "ISENTO" {
			in.IE = g.l.IE
		} else {
			out.Locais = append(out.Locais, DiagnosticoLocal{Tipo: g.tipo, Documento: g.l.Documento, UF: g.l.UF, Situacao: "ok", Mensagens: []string{"Local com CPF e sem IE: não há conferência a fazer no cadastro de contribuintes."}})
			continue
		}
		ret, simulado, err := s.consultarCadastro(ctx, in)
		if err != nil {
			return DiagnosticoLocais{}, err
		}
		out.Locais = append(out.Locais, diagnosticarLocal(g.tipo, *g.l, ret, simulado))
	}
	return out, nil
}

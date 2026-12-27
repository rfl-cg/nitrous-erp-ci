package cadastros

import (
	"context"
	"regexp"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/shopspring/decimal"

	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/br"
	"nitrous/api/internal/platform/perms"
	"nitrous/api/internal/platform/texto"
)

// Migração de outro sistema (gestaoclick-63): quem vem de fora nunca fica de fora por causa de um campo. O que é longo demais ou está
// em formato errado é cortado ou vai para as observações, e cada ajuste vira um aviso no relatório. A planilha não usa isto: lá a linha
// é recusada e a pessoa corrige o arquivo.

// reSeparaFones separa um campo que traz mais de um telefone: «a / b», «a; b», «a, b», «a | b», «a e b» ou «a ou b».
var reSeparaFones = regexp.MustCompile(`\s*(?:[/|;,]|\s(?:e|ou)\s)\s*`)

// SepararTelefones devolve os números de um campo. Só separa quando cada parte é um número inteiro (8 dígitos ou mais): «9999-0001/2»
// fica como está.
func SepararTelefones(s string) []string {
	s = strings.TrimSpace(s)
	if s == "" {
		return nil
	}
	var partes []string
	for _, p := range reSeparaFones.Split(s, -1) {
		if p = strings.TrimSpace(p); p == "" {
			continue
		}
		if len(br.Digits(p)) < 8 {
			return []string{s}
		}
		partes = append(partes, p)
	}
	if len(partes) < 2 {
		return []string{s}
	}
	return partes
}

// AjustarTelefones põe o primeiro número em telefone e o segundo em celular (se o celular estiver vazio). Os que sobram, e o número que
// não cabe, voltam em resto. mudou diz se algo saiu do lugar em que veio.
func AjustarTelefones(telefone, celular string) (tel, cel string, resto []string, mudou bool) {
	t, c := SepararTelefones(telefone), SepararTelefones(celular)
	mudou = len(t) > 1 || len(c) > 1
	cabe := func(n string) bool { return utf8.RuneCountInString(n) <= texto.MaxTelefone }
	por := func(dst *string, l []string) []string {
		if len(l) == 0 || !cabe(l[0]) {
			return l
		}
		*dst = l[0]
		return l[1:]
	}
	sobraT, sobraC := por(&tel, t), por(&cel, c)
	if cel == "" && len(sobraT) > 0 && cabe(sobraT[0]) {
		cel, sobraT = sobraT[0], sobraT[1:]
	}
	resto = append(sobraT, sobraC...)
	return tel, cel, resto, mudou || len(resto) > 0
}

// AjustarParaMigracao deixa a pessoa de outro sistema caber no cadastro e devolve os avisos (sem os valores: eles vão para as
// observações da ficha). externo é o id na origem, para dar nome a quem veio sem nenhum.
func AjustarParaMigracao(in *PessoaInput, externo string) []string {
	var notas, avisos []string
	guardar := func(rotulo, valor, aviso string) {
		notas = append(notas, rotulo+" no sistema antigo: "+valor)
		avisos = append(avisos, aviso)
	}
	cortar := func(campo *string, max int, rotulo string) {
		if utf8.RuneCountInString(*campo) <= max {
			return
		}
		guardar(rotulo, *campo, rotulo+" excedia o limite e foi reduzido; o texto completo está nas observações.")
		*campo = texto.Limitar(*campo, max)
	}
	in.Nome, in.RazaoSocial = strings.TrimSpace(apperr.LimpaControle(in.Nome)), strings.TrimSpace(apperr.LimpaControle(in.RazaoSocial))
	if in.Nome == "" {
		if in.Nome = in.RazaoSocial; in.Nome == "" {
			in.Nome = "Sem nome (" + externo + " no sistema antigo)"
			avisos = append(avisos, "Cadastro sem nome: foi importado como «Sem nome» com o número dele no sistema antigo.")
		}
	}
	cortar(&in.Nome, texto.MaxNome, "Nome")
	cortar(&in.RazaoSocial, texto.MaxRazaoSocial, "Razão social")

	tel, cel, resto, mudou := AjustarTelefones(in.Telefone, in.Celular)
	in.Telefone, in.Celular = tel, cel
	if len(resto) > 0 {
		guardar("Outros telefones", strings.Join(resto, ", "), "Mais de um telefone no mesmo campo: o primeiro ficou em telefone, o segundo em celular e os demais nas observações.")
	} else if mudou {
		avisos = append(avisos, "Mais de um telefone no mesmo campo: o primeiro ficou em telefone e o segundo em celular.")
	}

	if in.Email = texto.NormalizarEmail(in.Email); in.Email != "" && !emailServe(in.Email) {
		todo := in.Email
		in.Email = ""
		for _, p := range strings.FieldsFunc(todo, func(r rune) bool { return strings.ContainsRune(" ;,/|", r) }) {
			if emailServe(p) {
				in.Email = p
				break
			}
		}
		guardar("E-mail", todo, "O campo de e-mail continha um texto que não é um único e-mail válido; o original está nas observações.")
	}

	if doc := documentoDoCadastro(in.TipoPessoa, in.Documento); in.Documento != "" {
		ruim := false
		switch in.TipoPessoa {
		case "PF":
			ruim = br.CPFComLetra(in.Documento) || doc != "" && !br.ValidCPF(doc)
		case "PJ":
			ruim = doc != "" && !br.ValidCNPJ(doc)
		}
		if ruim {
			guardar("CPF/CNPJ", in.Documento, "CPF/CNPJ inválido: o cadastro foi importado sem ele (o valor está nas observações).")
			in.Documento = ""
		}
	}
	if in.DataNascimento != "" {
		if _, ok := br.DataISO(in.DataNascimento); !ok {
			guardar("Nascimento", in.DataNascimento, "Data de nascimento ilegível: registrada nas observações.")
			in.DataNascimento = ""
		}
	}

	if len(in.Enderecos) > texto.MaxLinhasFilho {
		in.Enderecos = in.Enderecos[:texto.MaxLinhasFilho]
	}
	for i := range in.Enderecos {
		e := &in.Enderecos[i]
		if c := br.Digits(e.CEP); c != "" && len(c) != 8 {
			guardar("CEP", e.CEP, "CEP inválido: registrado nas observações.")
			e.CEP = ""
		}
		if uf := strings.ToUpper(strings.TrimSpace(e.UF)); uf != "" && !reUF.MatchString(uf) {
			guardar("Estado", e.UF, "Estado (UF) inválido: registrado nas observações.")
			e.UF = ""
		}
		cortar(&e.Logradouro, texto.MaxEndereco, "Logradouro")
		cortar(&e.Numero, texto.MaxNumeroEndereco, "Número do endereço")
		cortar(&e.Complemento, texto.MaxComplemento, "Complemento")
		cortar(&e.Bairro, texto.MaxEndereco, "Bairro")
		cortar(&e.Cidade, texto.MaxEndereco, "Cidade")
	}
	in.Contatos = slices.DeleteFunc(in.Contatos, func(c Contato) bool { return strings.TrimSpace(c.Valor) == "" })
	if len(in.Contatos) > texto.MaxLinhasFilho {
		in.Contatos = in.Contatos[:texto.MaxLinhasFilho]
		avisos = append(avisos, "A lista de contatos excedia o limite e foi reduzida.")
	}
	for i := range in.Contatos {
		c := &in.Contatos[i]
		cortar(&c.Nome, texto.MaxContatoNome, "Nome do contato")
		cortar(&c.Valor, texto.MaxContatoValor, "Contato")
		cortar(&c.Observacao, texto.MaxTextoCurto, "Observação do contato")
	}

	// o que foi tirado dos campos vem antes: se as observações passarem do limite, ele fica
	if len(notas) > 0 {
		in.Observacoes = strings.TrimSpace(strings.Join(notas, "\n") + "\n" + in.Observacoes)
	}
	if utf8.RuneCountInString(in.Observacoes) > texto.MaxObservacoes {
		in.Observacoes = texto.Limitar(in.Observacoes, texto.MaxObservacoes)
		avisos = append(avisos, "As observações excediam o limite e foram reduzidas.")
	}
	return avisos
}

func emailServe(s string) bool {
	return utf8.RuneCountInString(s) <= texto.MaxEmail && texto.EmailValido(s)
}

// Fusao conta o que aconteceu quando outro registro da origem, com o mesmo CPF/CNPJ, virou a mesma pessoa.
type Fusao struct {
	OutroNome              string
	LimiteAntes, LimiteFim *string // nil = sem limite
	AtivoAntes, AtivoFim   bool
}

// FundirTx junta um segundo registro da origem à pessoa que o primeiro já criou. O ativo vale mais que o inativo (os dados do inativo
// não passam por cima); entre dois na mesma situação, os campos preenchidos do segundo entram e fica o MENOR limite de crédito.
func (s *Service) FundirTx(ctx context.Context, tx pgx.Tx, papel Papel, id uuid.UUID, in PessoaInput) (Fusao, error) {
	if err := perms.Require(ctx, papel.perm("editar")); err != nil {
		return Fusao{}, err
	}
	antes, err := obter(ctx, tx, papel, id, false)
	if err != nil {
		return Fusao{}, err
	}
	ativoAntes := antes.Ativo == nil || *antes.Ativo
	ativoIn := in.Ativo == nil || *in.Ativo
	f := Fusao{OutroNome: antes.Nome, LimiteAntes: antes.LimiteCredito, AtivoAntes: ativoAntes, LimiteFim: antes.LimiteCredito, AtivoFim: ativoAntes}
	if ativoAntes && !ativoIn {
		return f, nil
	}
	limpo := in
	limparControles(&limpo)
	if err := s.validar(ctx, tx, papel, &limpo, nil); err != nil {
		return f, err
	}
	novo := sobrepor(antes.PessoaInput, limpo)
	if ativoIn && !ativoAntes {
		novo.LimiteCredito, novo.PermiteExcederLimite = limpo.LimiteCredito, limpo.PermiteExcederLimite
	} else {
		novo.LimiteCredito = menorLimite(antes.LimiteCredito, limpo.LimiteCredito)
		novo.PermiteExcederLimite = antes.PermiteExcederLimite && limpo.PermiteExcederLimite
	}
	f.LimiteFim, f.AtivoFim = novo.LimiteCredito, ativoIn
	return f, s.regravarTx(ctx, tx, papel, id, antes, novo)
}

// menorLimite devolve o menor limite; sem limite (nil) é o maior de todos.
func menorLimite(a, b *string) *string {
	if a == nil {
		return b
	}
	if b == nil {
		return a
	}
	x, errX := decimal.NewFromString(*a)
	y, errY := decimal.NewFromString(*b)
	if errX != nil || (errY == nil && y.LessThan(x)) {
		return b
	}
	return a
}

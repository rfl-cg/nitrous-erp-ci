package cadastros

import (
	"context"
	"encoding/json"
	"errors"
	"strings"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"nitrous/api/internal/numeracao"
	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/audit"
	"nitrous/api/internal/platform/authctx"
	"nitrous/api/internal/platform/br"
	"nitrous/api/internal/platform/db"
	"nitrous/api/internal/platform/perms"
)

// LoteUpsert grava muitas pessoas de uma vez (migração de dados) sem uma ida ao banco por consulta: lê numa tacada só o que
// UpsertTx leria linha a linha (campos extras, cadastros com o mesmo CPF/CNPJ ou nome) e manda cada linha ao banco num único
// envio (pgx.Batch) com o próprio savepoint. Linha que não muda nada não vai ao banco. As regras são as de UpsertTx.
// Uso: PrepararLote; para cada linha Planejar (só memória); ReservarCodigos; para cada plano Executar. Vale para uma transação.
type LoteUpsert struct {
	s       *Service
	papel   Papel
	novos   map[string]bool // nomes sem documento criados neste lote (compartilhado entre blocos)
	porDoc  map[string][]uuid.UUID
	porNome map[string][]uuid.UUID
	atual   map[uuid.UUID]*PessoaInput // o que cada pessoa tem agora (com as mudanças já planejadas)
	codigos map[uuid.UUID]int64
}

// PlanoPessoa é o que a linha vai fazer.
type PlanoPessoa struct {
	ResultadoUpsert
	SemMudanca bool // a pessoa já está como a planilha diz: nada a gravar
	in         PessoaInput
	antes      *PessoaInput
}

// PrepararLote carrega o que as linhas vão consultar. Devolve também o contexto em que os campos extras são lidos uma vez só.
func (s *Service) PrepararLote(ctx context.Context, tx pgx.Tx, papel Papel, ins []PessoaInput, novos map[string]bool) (*LoteUpsert, context.Context, error) {
	ctx = ComCacheExtras(ctx)
	if novos == nil {
		novos = map[string]bool{}
	}
	l := &LoteUpsert{s: s, papel: papel, novos: novos, porDoc: map[string][]uuid.UUID{}, porNome: map[string][]uuid.UUID{},
		atual: map[uuid.UUID]*PessoaInput{}, codigos: map[uuid.UUID]int64{}}
	docs, nomes := map[string]bool{}, map[string]bool{}
	for _, in := range ins {
		if d := strings.TrimSpace(in.Documento); d != "" {
			for _, v := range []string{d, br.Doc(d), br.Digits(d)} {
				if v != "" {
					docs[v] = true
				}
			}
		} else if n := strings.ToLower(strings.TrimSpace(in.Nome)); n != "" {
			nomes[n] = true
		}
	}
	ids := map[uuid.UUID]bool{}
	if len(docs) > 0 {
		rows, err := tx.Query(ctx, `SELECT id, documento FROM pessoas WHERE papel = $1 AND documento = ANY($2) AND deleted_at IS NULL`, string(papel), chaves(docs))
		if err != nil {
			return nil, ctx, err
		}
		for rows.Next() {
			var id uuid.UUID
			var d string
			if err := rows.Scan(&id, &d); err != nil {
				return nil, ctx, err
			}
			l.porDoc[d] = append(l.porDoc[d], id)
			ids[id] = true
		}
		if err := rows.Err(); err != nil {
			return nil, ctx, err
		}
	}
	if len(nomes) > 0 {
		rows, err := tx.Query(ctx, `SELECT id, lower(nome) FROM pessoas WHERE papel = $1 AND documento IS NULL AND deleted_at IS NULL AND lower(nome) = ANY($2)`, string(papel), chaves(nomes))
		if err != nil {
			return nil, ctx, err
		}
		for rows.Next() {
			var id uuid.UUID
			var n string
			if err := rows.Scan(&id, &n); err != nil {
				return nil, ctx, err
			}
			l.porNome[n] = append(l.porNome[n], id)
			ids[id] = true
		}
		if err := rows.Err(); err != nil {
			return nil, ctx, err
		}
	}
	if err := l.carregarAtuais(ctx, tx, ids); err != nil {
		return nil, ctx, err
	}
	return l, ctx, nil
}

func chaves(m map[string]bool) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	return out
}

// carregarAtuais lê os dados das pessoas que as linhas vão atualizar (os mesmos campos de PessoaInput).
func (l *LoteUpsert) carregarAtuais(ctx context.Context, tx pgx.Tx, ids map[uuid.UUID]bool) error {
	if len(ids) == 0 {
		return nil
	}
	lista := make([]uuid.UUID, 0, len(ids))
	for id := range ids {
		lista = append(lista, id)
	}
	rows, err := tx.Query(ctx, `SELECT id, codigo, tipo_pessoa, ativo, nome, coalesce(razao_social,''), coalesce(documento,''), coalesce(rg,''), data_nascimento::text,
			coalesce(ie,''), ie_isento, tipo_contribuinte, coalesce(im,''), coalesce(suframa,''), coalesce(responsavel,''), coalesce(email,''), coalesce(telefone,''),
			coalesce(celular,''), coalesce(fax,''), coalesce(site,''), pais, vendedor_id, limite_credito::text, permite_exceder_limite, coalesce(observacoes,''), campos_extras
		FROM pessoas WHERE id = ANY($1) AND papel = $2 AND deleted_at IS NULL`, lista, string(l.papel))
	if err != nil {
		return err
	}
	for rows.Next() {
		var id uuid.UUID
		var cod int64
		var in PessoaInput
		var ativo bool
		var dn *string
		var extras []byte
		if err := rows.Scan(&id, &cod, &in.TipoPessoa, &ativo, &in.Nome, &in.RazaoSocial, &in.Documento, &in.RG, &dn, &in.IE, &in.IEIsento, &in.TipoContribuinte, &in.IM,
			&in.Suframa, &in.Responsavel, &in.Email, &in.Telefone, &in.Celular, &in.Fax, &in.Site, &in.Pais, &in.VendedorID, &in.LimiteCredito, &in.PermiteExcederLimite,
			&in.Observacoes, &extras); err != nil {
			return err
		}
		in.Ativo = &ativo
		if dn != nil {
			in.DataNascimento = *dn
		}
		_ = json.Unmarshal(extras, &in.CamposExtras)
		l.atual[id] = &in
		l.codigos[id] = cod
	}
	if err := rows.Err(); err != nil {
		return err
	}
	rows, err = tx.Query(ctx, `SELECT pessoa_id, tipo_endereco_id, principal, coalesce(cep,''), coalesce(logradouro,''), coalesce(numero,''), coalesce(complemento,''),
		coalesce(bairro,''), coalesce(cidade,''), coalesce(uf,''), coalesce(codigo_ibge,'') FROM pessoa_enderecos WHERE pessoa_id = ANY($1) ORDER BY pessoa_id, ordem`, lista)
	if err != nil {
		return err
	}
	for rows.Next() {
		var id uuid.UUID
		var e Endereco
		if err := rows.Scan(&id, &e.TipoEnderecoID, &e.Principal, &e.CEP, &e.Logradouro, &e.Numero, &e.Complemento, &e.Bairro, &e.Cidade, &e.UF, &e.CodigoIBGE); err != nil {
			return err
		}
		if p := l.atual[id]; p != nil {
			p.Enderecos = append(p.Enderecos, e)
		}
	}
	if err := rows.Err(); err != nil {
		return err
	}
	rows, err = tx.Query(ctx, `SELECT pessoa_id, tipo_contato_id, coalesce(nome,''), valor, coalesce(observacao,'') FROM pessoa_contatos WHERE pessoa_id = ANY($1) ORDER BY pessoa_id, ordem`, lista)
	if err != nil {
		return err
	}
	for rows.Next() {
		var id uuid.UUID
		var c Contato
		if err := rows.Scan(&id, &c.TipoContatoID, &c.Nome, &c.Valor, &c.Observacao); err != nil {
			return err
		}
		if p := l.atual[id]; p != nil {
			p.Contatos = append(p.Contatos, c)
		}
	}
	return rows.Err()
}

// Planejar valida a linha e decide o que fazer (criar, atualizar ou nada), só com o que está na memória.
func (l *LoteUpsert) Planejar(ctx context.Context, tx pgx.Tx, in PessoaInput) (*PlanoPessoa, error) {
	limparControles(&in)
	if err := l.s.validar(ctx, tx, l.papel, &in, nil); err != nil {
		return nil, err
	}
	chaveNome := strings.ToLower(strings.TrimSpace(in.Nome))
	var id uuid.UUID
	var achou bool
	if in.Documento != "" {
		switch ids := l.porDoc[in.Documento]; len(ids) {
		case 0:
		case 1:
			id, achou = ids[0], true
		default:
			return nil, apperr.Invalid(map[string]string{"documento": "Há mais de um cadastro com este CPF/CNPJ; resolva os repetidos antes de migrar."})
		}
	} else if !l.novos[chaveNome] {
		switch ids := l.porNome[chaveNome]; len(ids) {
		case 0:
		case 1:
			id, achou = ids[0], true
		default:
			return nil, apperr.Invalid(map[string]string{"nome": "Há mais de um cadastro com este nome e nenhum CPF/CNPJ para decidir qual é; informe o documento na planilha."})
		}
	}
	if !achou {
		if err := perms.Require(ctx, l.papel.perm("criar")); err != nil {
			return nil, err
		}
		id = uuid.Must(uuid.NewV7())
		copia := in
		l.atual[id] = &copia
		if in.Documento != "" {
			l.porDoc[in.Documento] = []uuid.UUID{id}
		} else {
			l.novos[chaveNome] = true
		}
		return &PlanoPessoa{ResultadoUpsert: ResultadoUpsert{ID: id, Criada: true}, in: in}, nil
	}
	if err := perms.Require(ctx, l.papel.perm("editar")); err != nil {
		return nil, err
	}
	antes := l.atual[id]
	if antes == nil {
		return nil, apperr.NotFound(l.papel.Nome())
	}
	base := *antes
	base.CamposExtras = make(map[string]any, len(antes.CamposExtras)) // a validação mexe no mapa: não pode ser o de antes
	for k, v := range antes.CamposExtras {
		base.CamposExtras[k] = v
	}
	novo := sobrepor(base, in)
	limparControles(&novo)
	if err := l.s.validar(ctx, tx, l.papel, &novo, antes.CamposExtras); err != nil {
		return nil, err
	}
	p := &PlanoPessoa{ResultadoUpsert: ResultadoUpsert{ID: id, PorNome: in.Documento == ""}, in: novo, antes: antes}
	if igual(*antes, novo) {
		p.SemMudanca = true
		return p, nil
	}
	copia := novo
	l.atual[id] = &copia
	return p, nil
}

// igual compara o que seria gravado com o que já está gravado (endereços e contatos por conteúdo, sem os ids).
func igual(a, b PessoaInput) bool {
	ja, _ := json.Marshal(a)
	jb, _ := json.Marshal(b)
	return string(ja) == string(jb)
}

// ReservarCodigos pega de uma vez os códigos das pessoas que serão criadas (uma só ida ao banco; as linhas com erro não gastam código).
func (l *LoteUpsert) ReservarCodigos(ctx context.Context, tx pgx.Tx, planos []*PlanoPessoa) error {
	var novas []*PlanoPessoa
	for _, p := range planos {
		if p != nil && p.Criada {
			novas = append(novas, p)
		}
	}
	primeiro, err := numeracao.ProximosCadastro(ctx, tx, numeracao.Tipo(l.papel), len(novas))
	if err != nil {
		return err
	}
	for i, p := range novas {
		l.codigos[p.ID] = primeiro + int64(i)
	}
	return nil
}

// comandos monta as gravações do plano.
func (l *LoteUpsert) comandos(ctx context.Context, p *PlanoPessoa) []comando {
	cod := l.codigos[p.ID]
	var cs []comando
	var sql string
	var args []any
	if p.Criada {
		cs = comandosNova(p.ID, l.papel, cod, criadorDe(ctx), p.in)
		sql, args = audit.Comando(ctx, string(l.papel), p.ID, "criado", map[string]any{"nome": p.in.Nome, "codigo": cod})
	} else {
		cs = comandosGravar(p.ID, cod, p.in)
		sql, args = audit.Comando(ctx, string(l.papel), p.ID, "atualizado", diff(Pessoa{PessoaInput: *p.antes}, Pessoa{PessoaInput: p.in}))
	}
	return append(cs, comando{sql, args})
}

// enviar manda os comandos ao banco numa ida só, dentro de um savepoint: se algum falhar, nenhum vale.
func enviar(ctx context.Context, tx pgx.Tx, cs []comando) error {
	b := &pgx.Batch{}
	//savepoint:ok o pgx.Batch manda SAVEPOINT e RELEASE no mesmo envio; db.ComSavepoint não cabe (QUAL-30)
	b.Queue(`SAVEPOINT migracao_lote`)
	for _, c := range cs {
		b.Queue(c.sql, c.args...)
	}
	//savepoint:ok o pgx.Batch manda SAVEPOINT e RELEASE no mesmo envio; db.ComSavepoint não cabe (QUAL-30)
	b.Queue(`RELEASE SAVEPOINT migracao_lote`)
	res := tx.SendBatch(ctx, b)
	var err error
	for range b.QueuedQueries {
		if _, e := res.Exec(); e != nil && err == nil {
			err = e
		}
	}
	if e := res.Close(); err == nil {
		err = e
	}
	if err != nil {
		// o erro do desfazer não se perde (DUP-148): a transação pode ter ficado inutilizada, e quem chama precisa saber
		//savepoint:ok desfazer e liberar do envio acima, à mão; o erro volta sem embrulho (QUAL-30)
		_, rb := tx.Exec(ctx, `ROLLBACK TO SAVEPOINT migracao_lote`)
		//savepoint:ok desfazer e liberar do envio acima, à mão; o erro volta sem embrulho (QUAL-30)
		_, rel := tx.Exec(ctx, `RELEASE SAVEPOINT migracao_lote`)
		if rb != nil {
			rb = &db.ErroSavepoint{Etapa: "desfazer", Err: rb}
		}
		if rel != nil {
			rel = &db.ErroSavepoint{Etapa: "liberar", Err: rel}
		}
		if rb != nil || rel != nil { // sem falha no desfazer, o erro original volta sem embrulho
			err = errors.Join(err, rb, rel)
		}
	}
	return err
}

// Executar grava o plano de uma linha (um envio ao banco, com savepoint próprio: se falhar, desfaz só esta linha).
func (l *LoteUpsert) Executar(ctx context.Context, tx pgx.Tx, p *PlanoPessoa) error {
	if p.SemMudanca {
		return nil
	}
	if err := enviar(ctx, tx, l.comandos(ctx, p)); err != nil {
		l.desfazer(p)
		return err
	}
	return nil
}

const linhasPorEnvio = 250

// ExecutarTodos grava os planos de várias linhas, linhasPorEnvio de cada vez num único envio (um savepoint por envio, não por
// linha: savepoints demais deixam o banco lento para todos). Se um envio falhar, regrava as linhas dele uma a uma para achar
// a que falhou. Devolve o erro de cada plano (nil quando gravou), na mesma ordem.
func (l *LoteUpsert) ExecutarTodos(ctx context.Context, tx pgx.Tx, planos []*PlanoPessoa) []error {
	erros := make([]error, len(planos))
	for de := 0; de < len(planos); de += linhasPorEnvio {
		ate := min(de+linhasPorEnvio, len(planos))
		var cs []comando
		for _, p := range planos[de:ate] {
			if !p.SemMudanca {
				cs = append(cs, l.comandos(ctx, p)...)
			}
		}
		if len(cs) == 0 || enviar(ctx, tx, cs) == nil {
			continue
		}
		for i := de; i < ate; i++ {
			erros[i] = l.Executar(ctx, tx, planos[i])
		}
	}
	return erros
}

// desfazer tira da memória a pessoa que não chegou a ser gravada.
func (l *LoteUpsert) desfazer(p *PlanoPessoa) {
	if !p.Criada {
		if p.antes != nil {
			l.atual[p.ID] = p.antes
		}
		return
	}
	delete(l.atual, p.ID)
	if d := p.in.Documento; d != "" {
		delete(l.porDoc, d)
	} else {
		delete(l.novos, strings.ToLower(strings.TrimSpace(p.in.Nome)))
	}
}

func criadorDe(ctx context.Context) *uuid.UUID {
	if pr := authctx.Atual(ctx); pr.UserID != uuid.Nil {
		return &pr.UserID
	}
	return nil
}

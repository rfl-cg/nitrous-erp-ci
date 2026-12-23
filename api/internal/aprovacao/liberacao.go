package aprovacao

import (
	"context"
	"errors"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/token"
)

// Q14: quem aprova o pedido de um agente libera, no mesmo clique, o limite que barrou a execução. Aqui ficam as peças que o
// aprovacaomcp e as vendas partilham (as vendas já importam este pacote).

type chaveGerenteAprovador struct{}

type gerenteAprovador struct {
	funcionario  uuid.UUID
	nome, codigo string
}

// ComGerenteAprovador faz a gravação seguinte contar como se o gerente tivesse digitado o próprio código. Só o aprovacaomcp chama,
// depois de conferir que quem aprova tem código de gerente e não é quem pediu. O código é sorteado e nunca sai do servidor.
func ComGerenteAprovador(ctx context.Context, funcionario uuid.UUID, nome string) context.Context {
	return context.WithValue(ctx, chaveGerenteAprovador{}, gerenteAprovador{funcionario, nome, "aprovador:" + token.URL(16)})
}

// GerenteAprovador devolve o gerente que está liberando pela aprovação e o código interno que o representa.
func GerenteAprovador(ctx context.Context) (funcionario uuid.UUID, nome, codigo string, ok bool) {
	g, ok := ctx.Value(chaveGerenteAprovador{}).(gerenteAprovador)
	return g.funcionario, g.nome, g.codigo, ok
}

// DocumentoDoErro devolve o documento que um erro de limite ou de alçada diz esperar aprovação (ComDocumento). Havendo mais de um
// tipo (o pagamento automático de uma compra), o que falta é o último.
func DocumentoDoErro(erro error) (Tipo, uuid.UUID, bool) {
	var e erroDoDocumento
	if !errors.As(erro, &e) || len(e.tipos) == 0 {
		return "", uuid.Nil, false
	}
	return e.tipos[len(e.tipos)-1], e.alvo, true
}

// ExisteDocumento diz se o documento está gravado e ao alcance de quem olha: o que nasceu na execução que falhou não ficou.
func ExisteDocumento(ctx context.Context, tx pgx.Tx, tipo Tipo, id uuid.UUID) (bool, error) {
	_, err := carregarAlvo(ctx, tx, tipo, id)
	var ae *apperr.Error
	if errors.As(err, &ae) {
		return false, nil
	}
	return err == nil, err
}

// SemLinks devolve o service que não manda link de aprovação: o pedido que nasce para ser decidido na mesma hora não avisa ninguém.
func (s Service) SemLinks() *Service {
	s.semLinks = true
	return &s
}

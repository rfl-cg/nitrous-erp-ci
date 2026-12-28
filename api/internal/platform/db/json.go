package db

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"reflect"
)

// DecodificarJSON lê uma coluna jsonb em destino. Coluna vazia ou NULL (raw sem bytes, ou só espaço) não é erro e deixa o destino
// como está; o literal null também não é erro e tem o efeito de sempre do json.Unmarshal (um mapa vira nil). JSON quebrado devolve «<onde>: JSON inválido no banco: ...», sem o conteúdo (pode ter dado
// pessoal): o chamador propaga, em vez de seguir com «vazio» e gravar ou emitir em cima de dado perdido (ROB-53). onde é o nome da
// coluna (ex.: «reajuste.regra»).
func DecodificarJSON(raw []byte, destino any, onde string) error {
	raw = bytes.TrimSpace(raw)
	if len(raw) == 0 {
		return nil
	}
	if err := json.Unmarshal(raw, destino); err != nil {
		return fmt.Errorf("%s: JSON inválido no banco: %w", onde, semConteudo(err))
	}
	return nil
}

// DecodificarJSONOuVazio é a leitura de coluna que só enfeita a tela (campos extras, endereço, histórico, configuração): se o JSON
// do banco não cabe no destino, o erro vai para o log (slog.Warn, com a coluna e sem o conteúdo) e o destino volta ao valor zero.
// A tela abre, a pessoa consegue corrigir o registro. Em fluxo de dinheiro, nota ou importação use DecodificarJSON e propague.
func DecodificarJSONOuVazio(ctx context.Context, raw []byte, destino any, onde string) {
	if err := DecodificarJSON(raw, destino, onde); err != nil {
		slog.WarnContext(ctx, "coluna jsonb ilegível; seguindo com o valor vazio", "coluna", onde, "err", err)
		if v := reflect.ValueOf(destino); v.Kind() == reflect.Pointer && !v.IsNil() {
			v.Elem().SetZero()
		}
	}
}

// LerConfigJSON decodifica a coluna jsonb de configuração (ex.: «vendas_config.config») em destino, que já vem com os valores
// padrão (os campos ausentes no JSON ficam como estão). Coluna vazia ou NULL não é erro. Se o JSON quebrado não cabe no destino:
// estrita (fluxos de venda, nota e dinheiro) devolve o erro de DecodificarJSON, sem mexer no que faltar; tolerante (a tela de
// configuração) registra o erro no log (slog.Warn, com a coluna e sem o conteúdo), troca o destino por padrao() e devolve nil,
// para a pessoa abrir a tela e poder salvar de novo (ROB-53, DUP-180).
func LerConfigJSON[T any](ctx context.Context, raw []byte, destino *T, padrao func() T, onde string, estrita bool) error {
	err := DecodificarJSON(raw, destino, onde)
	if err == nil {
		return nil
	}
	if estrita {
		return err
	}
	slog.WarnContext(ctx, "configuração ilegível; usando o padrão", "coluna", onde, "err", err)
	*destino = padrao()
	return nil
}

// semConteudo troca os erros do encoding/json que citam um pedaço do texto (o caractere ou o valor lido) por uma descrição sem ele.
func semConteudo(err error) error {
	switch e := err.(type) {
	case *json.SyntaxError:
		return fmt.Errorf("sintaxe inválida na posição %d", e.Offset)
	case *json.UnmarshalTypeError:
		return fmt.Errorf("tipo %s não cabe em %s", e.Value, e.Type)
	}
	return err
}

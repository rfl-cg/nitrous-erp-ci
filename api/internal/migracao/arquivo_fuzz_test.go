package migracao

import (
	"reflect"
	"strings"
	"testing"

	"github.com/xuri/excelize/v2"

	"nitrous/api/internal/cadastros"
)

func FuzzLerArquivoMigracao(f *testing.F) {
	f.Add("clientes.csv", []byte("Nome;CPF\nCliente Teste;529.982.247-25\n"))
	f.Add("clientes.txt", []byte("Nome\nCliente Teste\n"))
	x := excelize.NewFile()
	defer x.Close()
	if err := x.SetSheetRow("Sheet1", "A1", &[]string{"Nome", "CPF"}); err != nil {
		f.Fatal(err)
	}
	if err := x.SetSheetRow("Sheet1", "A2", &[]string{"Cliente Teste", "529.982.247-25"}); err != nil {
		f.Fatal(err)
	}
	buf, err := x.WriteToBuffer()
	if err != nil {
		f.Fatal(err)
	}
	f.Add("clientes.XLSX", buf.Bytes())
	f.Fuzz(func(t *testing.T, nome string, data []byte) {
		if len(nome) > 512 || len(data) > 64<<10 {
			return
		}
		rows, err := lerArquivo(nome, data)
		ext := strings.ToLower(nome)
		if !strings.HasSuffix(ext, ".csv") && !strings.HasSuffix(ext, ".xlsx") {
			if err == nil {
				t.Fatal("aceitou extensão fora dos formatos de importação")
			}
			return
		}
		esperado, parseErr := cadastros.LerPlanilhaAte(nome, data, maxLinhas)
		if (err == nil) != (parseErr == nil) || (err == nil && !reflect.DeepEqual(rows, esperado)) {
			t.Fatal("importação genérica divergiu do leitor da planilha")
		}
	})
}

package fiscal

import "testing"

func FuzzChaveAcesso(f *testing.F) {
	f.Add("35261112345678000195550010000001231123456788")
	f.Add("35261112ABC34501DE3555001000000123112345678")
	f.Add("")
	f.Fuzz(func(t *testing.T, s string) {
		if len(s) > 512 {
			return
		}
		err := ValidarChave(s)
		if len(s) != 43 && len(s) != 44 {
			if err == nil {
				t.Fatal("aceitou chave com tamanho incorreto")
			}
			return
		}
		if len(s) == 43 && err == nil {
			t.Fatal("aceitou chave de 43 caracteres")
		}
		base := s[:43]
		dv, dvErr := DigitoVerificador(base)
		if dvErr != nil {
			if err == nil {
				t.Fatal("aceitou chave cuja base é inválida")
			}
			return
		}
		if dv < 0 || dv > 9 {
			t.Fatalf("DV fora do intervalo: %d", dv)
		}
		certo := byte('0' + dv)
		errado := byte('0' + (dv+1)%10)
		if ValidarChave(base+string(certo)) != nil || ValidarChave(base+string(errado)) == nil {
			t.Fatal("validação não distingue DV correto de incorreto")
		}
		if len(s) == 44 && (err == nil) != (s[43] == certo) {
			t.Fatal("validação divergiu do DV calculado")
		}
	})
}

package pfx

import (
	"crypto/x509/pkix"
	"errors"
)

// O orçamento pertence a uma leitura, sem estado global nem compartilhamento entre arquivos.
func reservarIteracoes(total *int, n, vezes int) error {
	if err := validarIteracoes(n); err != nil {
		return err
	}
	custo := n * vezes
	if custo > 2_000_000-*total {
		return errors.New("pkcs12: formato inválido: orçamento total de iterações excede 2000000")
	}
	*total += custo
	return nil
}

func reservarAlgoritmo(total *int, alg pkix.AlgorithmIdentifier) error {
	if alg.Algorithm.Equal(oidPBES2) {
		var params pbes2Params
		if err := unmarshal(alg.Parameters.FullBytes, &params); err != nil {
			return err
		}
		var kdf pbkdf2Params
		if err := unmarshal(params.Kdf.Parameters.FullBytes, &kdf); err != nil {
			return err
		}
		// PBKDF2 pode produzir dois blocos (AES-256 com SHA-1).
		vezes := 1
		if (len(kdf.Prf.Algorithm) == 0 || kdf.Prf.Algorithm.Equal(oidHmacWithSHA1)) && !params.EncryptionScheme.Algorithm.Equal(oidAES128CBC) {
			vezes = 2
		}
		return reservarIteracoes(total, kdf.Iterations, vezes)
	}
	var params pbeParams
	if err := unmarshal(alg.Parameters.FullBytes, &params); err != nil {
		return err
	}
	// PBE legado deriva chave e IV; 3DES precisa de dois blocos para a chave.
	vezes := 2
	if alg.Algorithm.Equal(oidPBEWithSHAAnd3KeyTripleDESCBC) {
		vezes = 3
	}
	return reservarIteracoes(total, params.Iterations, vezes)
}

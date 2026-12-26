package storage

import (
	"fmt"

	"nitrous/api/internal/platform/config"
)

// FromConfig escolhe o armazenamento por NITROUS_STORAGE_DRIVER: «disk» (padrão, UploadDir) ou «s3» (bucket S3/R2).
// As chaves do bucket vêm só do arquivo 600; em produção nunca se permite endpoint local.
func FromConfig(cfg config.Config) (Storage, error) {
	switch cfg.StorageDriver {
	case "", "disk":
		return Disk{Dir: cfg.UploadDir}, nil
	case "s3":
		s, err := S3DeConfig(cfg)
		if err != nil {
			return nil, err // não devolver um *S3 nulo dentro da interface
		}
		return s, nil
	}
	return nil, fmt.Errorf("NITROUS_STORAGE_DRIVER: use disk ou s3")
}

// S3DeConfig monta o cliente S3 com as variáveis NITROUS_S3_*, qualquer que seja o driver (a cópia disco para bucket
// roda com o driver ainda em disk).
func S3DeConfig(cfg config.Config) (*S3, error) {
	acesso, segredo, err := LerCredenciais(cfg.S3CredenciaisArquivo)
	if err != nil {
		return nil, err
	}
	return NovoS3(ConfigS3{
		Endpoint: cfg.S3Endpoint, Bucket: cfg.S3Bucket, Regiao: cfg.S3Regiao, Prefixo: cfg.S3Prefixo,
		AccessKeyID: acesso, SecretKey: segredo, PermitirLocal: cfg.S3PermitirLocal && cfg.Env != "prod",
	})
}

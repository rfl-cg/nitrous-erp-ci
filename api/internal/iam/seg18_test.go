package iam

import (
	"testing"
	"time"

	"github.com/golang-jwt/jwt/v5"
	"github.com/google/uuid"

	"nitrous/api/internal/platform/segredo"
)

func TestAssinadoresSeg18(t *testing.T) {
	const seg = "segredo-de-teste-com-mais-de-32-caracteres"
	s := NewService(nil, seg)
	tenant, uid := uuid.New(), uuid.New()

	// desafio da verificação em duas etapas
	d, err := s.assinarDesafio("codigo", tenant, uid, uuid.Nil, time.Minute, "hash-da-senha", "", "")
	if err != nil {
		t.Fatal(err)
	}
	info, err := s.lerDesafio(d, "codigo")
	if err != nil || !s.assin.desafio.Confere(func(k []byte) []byte { return []byte(impressaoSenha(k, "hash-da-senha")) }, []byte(info.sf)) {
		t.Fatalf("desafio novo: %v", err)
	}
	chaveAntiga := []byte("nitrous-2fa-desafio:" + seg)
	antigo, _ := jwt.NewWithClaims(jwt.SigningMethodHS256, desafioClaims{Tipo: "codigo", Tenant: tenant.String(), Im: 1, Sf: impressaoSenha(chaveAntiga, "hash-da-senha"),
		RegisteredClaims: jwt.RegisteredClaims{Subject: uid.String(), Audience: jwt.ClaimStrings{"nitrous-2fa"}, ExpiresAt: jwt.NewNumericDate(time.Now().Add(time.Minute))}}).SignedString(chaveAntiga)
	info, err = s.lerDesafio(antigo, "codigo")
	if err != nil || !s.assin.desafio.Confere(func(k []byte) []byte { return []byte(impressaoSenha(k, "hash-da-senha")) }, []byte(info.sf)) {
		t.Fatalf("desafio emitido antes da SEG-18 deveria abrir na janela: %v", err)
	}
	// desafio assinado com a chave de outra finalidade não abre
	outra, _ := segredo.Subchave([]byte(seg), "nitrous-codigos")
	cruzado, _ := jwt.NewWithClaims(jwt.SigningMethodHS256, desafioClaims{Tipo: "codigo", Tenant: tenant.String(),
		RegisteredClaims: jwt.RegisteredClaims{Subject: uid.String(), Audience: jwt.ClaimStrings{"nitrous-2fa"}, ExpiresAt: jwt.NewNumericDate(time.Now().Add(time.Minute))}}).SignedString(outra)
	if _, err := s.lerDesafio(cruzado, "codigo"); err == nil {
		t.Fatal("assinatura de outra finalidade não pode abrir o desafio")
	}

	// código de verificação (hash guardado) e e-mail (código e link)
	id := uuid.New()
	velhoCodigo := hashCodigoCom([]byte("nitrous-codigos:"+seg), id, uid, "login", "123456")
	if !s.codigoConfere(s.hashCodigo(id, uid, "login", "123456"), id, uid, "login", "123456") || !s.codigoConfere(velhoCodigo, id, uid, "login", "123456") {
		t.Fatal("hash novo e antigo do código deveriam conferir na janela")
	}
	if s.codigoConfere(velhoCodigo, id, uid, "login", "000000") {
		t.Fatal("código errado não confere")
	}
	velhoEmail := assinarEmailCom([]byte(seg), "codigo-email", "x:1")
	if !s.emailConfere(s.assinarEmail("codigo-email", "x:1"), "codigo-email", "x:1") || !s.emailConfere(velhoEmail, "codigo-email", "x:1") {
		t.Fatal("assinatura nova e antiga do e-mail deveriam conferir na janela")
	}
	if s.emailConfere(s.assinarEmail("outra-finalidade", "x:1"), "codigo-email", "x:1") {
		t.Fatal("finalidade do texto continua separando as assinaturas")
	}
	if hs := s.hashesNumero("a@nitrous.test"); len(hs) != 2 || hs[0] == hs[1] {
		t.Fatal("o teto por destino deveria contar o hash novo e o antigo")
	}

	// fora da janela
	s.AssinaturaLegada(false)
	if _, err := s.lerDesafio(antigo, "codigo"); err == nil {
		t.Fatal("fora da janela o desafio antigo não abre")
	}
	if s.codigoConfere(velhoCodigo, id, uid, "login", "123456") || s.emailConfere(velhoEmail, "codigo-email", "x:1") {
		t.Fatal("fora da janela o hash antigo não confere")
	}
	if len(s.hashesNumero("a@nitrous.test")) != 1 {
		t.Fatal("fora da janela só o hash novo")
	}
	if _, err := s.lerDesafio(d, "codigo"); err != nil {
		t.Fatalf("desafio novo segue abrindo: %v", err)
	}
}

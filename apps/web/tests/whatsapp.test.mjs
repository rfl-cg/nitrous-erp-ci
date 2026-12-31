import assert from "node:assert/strict";
import test from "node:test";
import { linkWhatsApp, temWhatsApp } from "../src/lib/whatsapp.ts";

test("DDI 55 só quando faltam dígitos (até 11)", () => {
  assert.equal(linkWhatsApp("1133334444", "oi"), "https://wa.me/551133334444?text=oi"); // 10
  assert.equal(linkWhatsApp("11999998888", "oi"), "https://wa.me/5511999998888?text=oi"); // 11
  assert.equal(linkWhatsApp("551133334444", "oi"), "https://wa.me/551133334444?text=oi"); // 12
  assert.equal(linkWhatsApp("5511999998888", "oi"), "https://wa.me/5511999998888?text=oi"); // 13
  assert.equal(linkWhatsApp("999998888", "oi"), "https://wa.me/55999998888?text=oi"); // 9
});

test("máscara e + são ignorados", () => {
  assert.equal(linkWhatsApp("(11) 99999-8888", "oi"), "https://wa.me/5511999998888?text=oi");
  assert.equal(linkWhatsApp("+55 11 99999-8888", "oi"), "https://wa.me/5511999998888?text=oi");
});

test("sem telefone abre a escolha de contato", () => {
  for (const v of ["", undefined, null, "abc"]) assert.equal(linkWhatsApp(v, "oi"), "https://wa.me/?text=oi");
});

test("texto com acento e & é codificado; sem texto não leva ?text=", () => {
  assert.equal(linkWhatsApp("11999998888", "Olá, João & Cia"), "https://wa.me/5511999998888?text=Ol%C3%A1%2C%20Jo%C3%A3o%20%26%20Cia");
  assert.equal(linkWhatsApp("11999998888"), "https://wa.me/5511999998888");
  assert.equal(linkWhatsApp("11999998888", ""), "https://wa.me/5511999998888?text=");
});

test("temWhatsApp decide pelos dígitos", () => {
  assert.equal(temWhatsApp("(11) 9999"), true);
  assert.equal(temWhatsApp(""), false);
  assert.equal(temWhatsApp("--"), false);
  assert.equal(temWhatsApp(undefined), false);
  assert.equal(temWhatsApp(null), false);
});

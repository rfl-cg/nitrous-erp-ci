// CEL-01: «Telas recentes» do Menu. Guardadas no aparelho, por pessoa (num aparelho dividido ninguém vê o caminho do outro).
import { useSyncExternalStore } from "react";
import { gravar, ler } from "../../lib/armazenamento";
import { criarAvisos } from "../../lib/store-externo";

export type TelaRecente = { to: string; search?: Record<string, string> };
const QUANTAS = 6;
const chave = (usuario: string) => `nitrous:telas-recentes:${usuario}`;
const avisos = criarAvisos();

const mesma = (a: TelaRecente, b: TelaRecente) => a.to === b.to && JSON.stringify(a.search ?? {}) === JSON.stringify(b.search ?? {});

function lerLista(usuario: string): string {
  return ler("local", chave(usuario)) ?? "[]";
}

export function guardarTelaRecente(usuario: string, tela: TelaRecente) {
  const antes = converter(lerLista(usuario));
  if (antes[0] && mesma(antes[0], tela)) return;
  gravar("local", chave(usuario), JSON.stringify([tela, ...antes.filter((t) => !mesma(t, tela))].slice(0, QUANTAS)));
  avisos.avisar();
}

function converter(texto: string): TelaRecente[] {
  try {
    const v: unknown = JSON.parse(texto);
    return Array.isArray(v) ? v.filter((t): t is TelaRecente => typeof (t as TelaRecente | null)?.to === "string") : [];
  } catch {
    // melhor-esforço: as recentes são só um atalho; guardado ilegível vira lista vazia
    return [];
  }
}

export function useTelasRecentes(usuario: string): TelaRecente[] {
  const texto = useSyncExternalStore(avisos.assinar, () => lerLista(usuario), () => "[]");
  return converter(texto);
}

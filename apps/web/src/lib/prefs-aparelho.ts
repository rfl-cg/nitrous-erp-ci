import { gravarPref, lerPref } from "./prefs-local.ts";

/**
 * Tema e densidade deste aparelho (não vão para a conta). O Shell e o «Configurar o Nitrous» leem e gravam o mesmo
 * `localStorage`, então o que a pessoa escolhe na tela «A cara da empresa» já vale quando ela chega ao sistema.
 */
export type PrefsAparelho = { theme?: string; density?: string };

const CHAVE = "nitrous:prefs";
const ehObjeto = (v: unknown): v is PrefsAparelho => typeof v === "object" && v !== null && !Array.isArray(v);

export function lerPrefs(): PrefsAparelho {
  return lerPref<PrefsAparelho>(CHAVE, {}, ehObjeto);
}

/** Só grava (sem mexer na tela). Valor igual ao de antes: o `JSON.stringify` do objeto na chave `nitrous:prefs`. */
export function gravarPrefs(p: PrefsAparelho) {
  gravarPref(CHAVE, p);
}

export function aplicarPrefs(p: PrefsAparelho) {
  document.documentElement.dataset.theme = p.theme ?? "light";
  document.documentElement.dataset.density = p.density ?? "comfortable";
  gravarPrefs(p);
}

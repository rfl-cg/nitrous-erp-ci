// Assinatura do cliente no Modo vendedor (VC-07): o hash do documento que ela cobre, a leitura da localização (opcional)
// e o envio ao sistema depois que o orçamento existe. A imagem e o instante ficam no rascunho (`RascunhoCampo.assinatura`).
import { useCallback, useEffect, useRef, useState } from "react";
import { ApiError } from "@nitrous/api-client";
import { passageiro, daLoja, ehLojaMudou, ehSuspensao, marcarSuspensao } from "../../lib/offline/envio";
import { api } from "../../lib/session";
import type { AssinaturaCampo } from "./carrinho";
import { assinaturaAlterada, assinaturaValida, recusouAFoto } from "./assinatura-regras";
import { hashDocumento } from "./hash";

// TEST-94: a conferência «a assinatura ainda vale?» mora em `assinatura-regras.ts` (carrega no Node); daqui saem as mesmas exportações de sempre.
export { assinaturaAlterada, assinaturaValida, hashDocumento };

// ---------- Localização (opcional, nunca bloqueia) ----------

export type Localizacao = { estado: "parada" | "lendo" | "registrada" | "sem"; lat?: number; lng?: number; precisao?: number };

/** Antes de pedir: o aparelho já respondeu («granted»/«denied»), vai perguntar («prompt») ou não sabe dizer. */
export async function permissaoLocalizacao(): Promise<"granted" | "denied" | "prompt" | "indisponivel"> {
  if (!("geolocation" in navigator)) return "indisponivel";
  try {
    const p = await navigator.permissions.query({ name: "geolocation" });
    return p.state;
  } catch {
    return "prompt";
  }
}

/** Lê a posição enquanto o cliente assina (leva segundos). Recusar, faltar sinal de GPS ou demorar: «sem localização», e a venda segue. */
export function useLocalizacao() {
  const [loc, setLoc] = useState<Localizacao>({ estado: "parada" });
  const atual = useRef(loc);
  const viva = useRef(true);
  useEffect(() => {
    viva.current = true;
    return () => void (viva.current = false);
  }, []);
  const publicar = (l: Localizacao) => {
    atual.current = l;
    if (viva.current) setLoc(l);
  };
  const iniciar = useCallback(() => {
    if (!("geolocation" in navigator)) return publicar({ estado: "sem" });
    publicar({ estado: "lendo" });
    try {
      navigator.geolocation.getCurrentPosition(
        (p) => publicar({ estado: "registrada", lat: p.coords.latitude, lng: p.coords.longitude, precisao: Math.round(p.coords.accuracy) }),
        () => publicar({ estado: "sem" }),
        { enableHighAccuracy: true, timeout: 12_000, maximumAge: 60_000 },
      );
    } catch {
      publicar({ estado: "sem" });
    }
  }, []);
  const semLocalizacao = useCallback(() => publicar({ estado: "sem" }), []);
  const zerar = useCallback(() => publicar({ estado: "parada" }), []);
  return { loc, atual, iniciar, semLocalizacao, zerar };
}

// ---------- Envio ao sistema ----------

/** `ok` ficou gravada (inclusive «já estava»); `ok_sem_foto` gravada, mas o sistema recusou a foto da fachada; `depois` sem rede ou o sistema não respondeu, tentar de novo; `alterado` o orçamento mudou desde que o cliente o viu. */
export type ResultadoAssinatura = "ok" | "ok_sem_foto" | "depois" | "alterado";

export const AVISO_SEM_FOTO = "A assinatura foi registrada sem a foto da fachada: o sistema não aceitou a foto.";

/**
 * Sobe a assinatura para o orçamento (`POST /orcamentos/{id}/assinatura-presencial`). `hashEsperado` é o `hash_atual` do documento que o
 * cliente viu e assinou: se o orçamento mudou desde então o sistema recusa (409) e o vendedor precisa colher outra assinatura, em vez de
 * valer a de um documento que o cliente nunca viu. Repetir o mesmo envio não duplica.
 */
export async function enviarAssinatura(pedidoId: string, nome: string, a: AssinaturaCampo, hashEsperado: string, lojaId?: string): Promise<ResultadoAssinatura> {
  try {
    await api.call(
      api.client.POST("/orcamentos/{id}/assinatura-presencial", {
        params: { path: { id: pedidoId } },
        headers: daLoja(lojaId),
        body: { nome, imagem: a.imagem, hash_cliente: a.hash, hash_esperado: hashEsperado, colhida_em: a.em, lat: a.lat, lng: a.lng, foto: a.foto },
      }),
    );
    marcarSuspensao(false);
    return "ok";
  } catch (e) {
    // outra loja na sessão: o 409 não diz nada sobre o documento; a assinatura continua guardada (TROCA-LOJA-63)
    // SEG-77: envio suspenso também não diz nada sobre o documento (o 409 da emergência não é «já assinado»)
    if (!(e instanceof ApiError) || ehLojaMudou(e) || ehSuspensao(e)) return "depois";
    // a foto é opcional: recusada, a assinatura sobe sem ela em vez de pedir para assinar de novo (e de novo)
    if (a.foto && recusouAFoto(e.status, e.fields)) {
      const sem = await enviarAssinatura(pedidoId, nome, { ...a, foto: undefined }, hashEsperado, lojaId);
      return sem === "ok" ? "ok_sem_foto" : sem;
    }
    if (e.status !== 409) return passageiro(e.status, { sessao: true }) ? "depois" : "alterado";
    // 409 é «outro documento» ou «já assinado»: o documento de agora diz qual
    try {
      const p = await api.call(api.client.GET("/orcamentos/{id}", { params: { path: { id: pedidoId } } }));
      if (p.assinatura.hash_atual !== hashEsperado) return "alterado";
      // só conta como enviada se o documento tem a assinatura; senão o traço fica guardado e tenta de novo
      return p.assinatura.estado === "assinado" ? "ok" : "depois";
    } catch {
      return "depois";
    }
  }
}

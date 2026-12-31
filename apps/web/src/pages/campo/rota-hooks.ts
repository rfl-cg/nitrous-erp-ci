// Hooks e utilitários compartilhados da rota de visitas (`/campo/rota`).
// Usados por `Rota.tsx` (computador/tablet) e `RotaCelular.tsx` (celular, CEL-07).
import { useMutation, useQueryClient } from "@tanstack/react-query";
import { useState } from "react";
import { capitalizar, fmtDiaSemanaMes, fmtHora } from "../../lib/datas";
import { msgErroSimples } from "../../lib/erro";
import { api } from "../../lib/session";
import { useToast } from "../../ui/ui";
import { lerPosicao, type Posicao } from "./rota-local";

export const ROTULO_FREQ: Record<string, string> = { semanal: "Semanal", quinzenal: "Quinzenal", mensal: "Mensal" };
export const dataLongaRota = (iso: string) => capitalizar(fmtDiaSemanaMes(`${iso}T12:00:00`, "long"));
export const dataCurtaRota = (iso: string) => fmtDiaSemanaMes(`${iso}T12:00:00`, "short");
export const horaRota = (iso: string) => fmtHora(iso);

export function useOrdenarRoteiro() {
  const toast = useToast();
  const qc = useQueryClient();
  return useMutation({
    mutationFn: (v: { rota: string; ids: string[] }) =>
      api.call(api.client.PUT("/crm-campo/roteiro/{rota_id}/ordem", { params: { path: { rota_id: v.rota } }, body: { cliente_ids: v.ids } })),
    onSuccess: () => {
      void qc.invalidateQueries({ queryKey: ["campo", "rota"] });
    },
    onError: (x) => {
      toast(msgErroSimples(x, "Não foi possível alterar a ordem."), "erro");
      void qc.invalidateQueries({ queryKey: ["campo", "rota"] });
    },
  });
}

export function usePosicaoEu() {
  const toast = useToast();
  const [eu, setEu] = useState<Posicao | null>(null);
  const centralizar = async () => {
    const p = await lerPosicao(10_000);
    if (typeof p === "object") setEu(p);
    else toast("Não foi possível obter o GPS agora.", "erro");
  };
  return { eu, centralizar };
}

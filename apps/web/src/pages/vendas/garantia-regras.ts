// Regras e consulta compartilhada de Garantia (computador, tablet e celular — CEL-08).
import { useState } from "react";
import { useDebouncedValor } from "../../lib/debounce";
import { api } from "../../lib/session";
import { useListaPaginada } from "../../lib/useListaPaginada";

export const SITUACAO_GARANTIA = { em_garantia: "Em garantia", vencida: "Vencida", sem_garantia: "Sem garantia" } as const;

export function useGarantiaConsulta() {
  const [q, setQ] = useState("");
  const busca = useDebouncedValor(q.trim(), 300);
  const [numero, setNumero] = useState("");
  const filtrou = busca !== "" || Number(numero) > 0;
  const lista = useListaPaginada(
    ["/garantias", busca, numero],
    (page, per_page) => api.call(api.client.GET("/garantias", { params: { query: { q: busca || undefined, numero: Number(numero) || undefined, page, per_page } } })),
    { enabled: filtrou },
  );
  return { q, setQ, busca, numero, setNumero, filtrou, lista, itens: lista.data?.items ?? [] };
}

import { useQuery } from "@tanstack/react-query";
import { hojeISO } from "../../lib/datas";
import { escopoDe } from "../../lib/offline/armazem";
import { lerCondicoes, lerFormas, lerRegras } from "../../lib/offline/leituras";
import { useMe } from "../../lib/session";
import { opcoesFalharam } from "../../ui/ErroCarregar";

/**
 * Teto de desconto do perfil (`null` = sem teto). Só para limitar o que se digita: quem decide é o servidor (`POST /campo/conferir`).
 * Sem sinal vale o último teto guardado no aparelho (VC-08).
 */
export function useRegrasCampo() {
  const { data: me } = useMe();
  const q = useQuery({
    queryKey: ["campo", "regras", me?.user_id, me?.loja_atual.id],
    enabled: !!me,
    staleTime: 5 * 60_000,
    networkMode: "always",
    retry: false,
    queryFn: () => lerRegras(escopoDe(me!)),
  });
  const v = q.data?.desconto_max_pct;
  const max = v == null ? null : Number(v);
  // `erro`: sem sinal e sem teto guardado no aparelho (TD-ERRO-LISTAS-e). O pedido segue como hoje (o servidor confere o desconto);
  // a tela só deixa de dizer «Sem teto de desconto» e oferece «Tentar de novo». Sem permissão (403) segue o texto de antes.
  // CRM-G11: saldo flex do mês (R$) guardado no aparelho; null = flex desligado. O servidor confere de novo no envio.
  const flex = q.data?.saldo_flex == null ? null : Number(q.data.saldo_flex);
  // PERM-16b: só o que ainda vale hoje nesta loja (o aparelho pode estar com as regras de dias atrás); o servidor confere o saldo no envio.
  const creditos = (q.data?.creditos ?? []).filter((c) => c.validade >= hojeISO() && (!c.loja_id || c.loja_id === me?.loja_atual.id));
  return { creditos, carregado: !q.isPending, descontoMax: max !== null && Number.isFinite(max) && max < 100 ? max : null, saldoFlex: flex !== null && Number.isFinite(flex) ? flex : null, limites: q.data?.limites ?? [], promos: q.data, erro: opcoesFalharam(q) ? q : undefined };
}

/** Formas de pagamento do campo: do sistema, ou as guardadas no aparelho quando não há sinal (VC-08). */
export function useFormasCampo() {
  const { data: me } = useMe();
  return useQuery({
    queryKey: ["campo", "formas", me?.user_id, me?.loja_atual.id],
    enabled: !!me,
    staleTime: 60_000,
    networkMode: "always",
    retry: false,
    queryFn: () => lerFormas(escopoDe(me!)),
  });
}

/** Condições de pagamento da empresa, com ou sem sinal. Sem a lista (sem permissão ou nada guardado), valem os prazos de fábrica. */
export function useCondicoesCampo() {
  const { data: me } = useMe();
  return useQuery({
    queryKey: ["campo", "condicoes", me?.user_id, me?.loja_atual.id],
    enabled: !!me,
    staleTime: 60_000,
    networkMode: "always",
    retry: false,
    queryFn: () => lerCondicoes(escopoDe(me!)),
  });
}

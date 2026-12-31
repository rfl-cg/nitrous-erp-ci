import { Clock, LockSimple } from "@phosphor-icons/react";
import { useQuery } from "@tanstack/react-query";
import { Link } from "@tanstack/react-router";
import { api } from "../lib/session";
import "./aviso-plano.css";

export const planoQuery = {
  queryKey: ["conta-plano"] as const,
  queryFn: () => api.call(api.client.GET("/conta/plano")),
  staleTime: 5 * 60_000,
};

/**
 * EMP-04: faixa no alto da tela nos últimos dias do teste e depois dele. Teste vencido = empresa só para consulta
 * (a API recusa gravações; nada é apagado). O sino traz o mesmo aviso; a página «Plano» explica e leva ao suporte.
 */
export function AvisoPlano() {
  // erro-silencioso: faixa de aviso; sem resposta do plano ela não aparece e a tela segue igual
  const { data } = useQuery({ ...planoQuery, retry: false });
  if (!data || !data.avisar_teste) return null;
  const dias = data.dias_restantes ?? 0;
  const vencido = data.teste_vencido;
  const texto = vencido
    ? "O período de teste terminou: a empresa está disponível apenas para consulta. Seus dados estão salvos."
    : dias <= 0
      ? "O período de teste termina hoje."
      : dias === 1
        ? "O período de teste termina amanhã."
        : `O período de teste termina em ${dias} dias.`;
  return (
    <div className={`aviso-plano ${vencido ? "vencido" : ""}`} role={vencido ? "alert" : "status"} data-testid="aviso-plano">
      {vencido ? <LockSimple className="ic" weight="bold" aria-hidden /> : <Clock className="ic" weight="bold" aria-hidden />}
      <span>{texto}</span>
      <Link to="/plano" className="aviso-plano-link">Ver plano</Link>
    </div>
  );
}

// Comunicados (LX-12): os comunicados que pedem atenção (sem ler ou sem confirmar), em destaque no topo do painel inicial.
import { useQuery } from "@tanstack/react-query";
import { Link } from "@tanstack/react-router";
import { api } from "../lib/session";
import { CartaoComunicado, COMUNICADOS_KEY } from "./comunicados-comum";

const NO_PAINEL = 3;

export default function ComunicadosDestaque() {
  const q = useQuery({
    queryKey: [...COMUNICADOS_KEY, "pendentes"],
    queryFn: () => api.call(api.client.GET("/comunicados", { params: { query: { pendentes: "sim", per_page: NO_PAINEL } } })),
    refetchInterval: 120_000,
    refetchOnWindowFocus: true,
    retry: 1,
  });
  // é um destaque no topo do painel: se a lista não vier, o painel segue sem ele (a tela «Comunicados» mostra o erro)
  const data = q.data;
  if (q.isError || !data?.total) return null;
  return (
    <section className="com-destaque" aria-label="Comunicados da empresa" data-testid="comunicados-destaque">
      {data.items.map((c) => (
        <CartaoComunicado key={c.id} c={c} resumo />
      ))}
      {data.total > NO_PAINEL && (
        <Link to={"/comunicados" as never} className="com-mais">
          Ver todos os {data.total} comunicados pendentes
        </Link>
      )}
    </section>
  );
}

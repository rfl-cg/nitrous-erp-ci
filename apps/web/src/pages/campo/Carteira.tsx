import { useQuery } from "@tanstack/react-query";
import { api } from "../../lib/session";
import { hojeISO, somaDias } from "../../lib/datas";
import { contagem } from "../../lib/format";
import { ErroCarregar, estadoDaLista } from "../../ui/ErroCarregar";
import { Empty, Spinner } from "../../ui/ui";
import "./crm-campo.css";

/** «Minha carteira»: quanto da carteira comprou e foi visitado nos últimos 30 dias, e quem falta. Precisa de sinal (não é guardado no aparelho). */
export function CarteiraCartao({ onAbrir }: { onAbrir?: (clienteId: string, nome: string) => void }) {
  const ate = hojeISO();
  const de = somaDias(ate, -30);
  const res = useQuery({ queryKey: ["crm", "carteira", de, ate], retry: false, staleTime: 60_000, queryFn: () => api.call(api.client.GET("/crm-campo/positivacao", { params: { query: { de, ate } } })) });
  const faltam = useQuery({ queryKey: ["crm", "faltam", de, ate], retry: false, staleTime: 60_000, queryFn: () => api.call(api.client.GET("/crm-campo/positivacao/clientes", { params: { query: { de, ate, situacao: "sem_compra", per_page: 8 } } })) });
  if (res.isLoading) return <div className="cp-centro"><Spinner /></div>;
  if (estadoDaLista(res, false) === "erro") return <ErroCarregar q={res} oque="a sua carteira" />;
  if (!res.data) return <Empty title="Carteira indisponível" text="Abra com conexão para ver a positivação da sua carteira." />;
  const v = res.data.vendedores.length === 1 ? res.data.vendedores[0]! : res.data.equipe;
  const curtas = v.visitas_curtas;
  return (
    <div className="crm-carteira" data-testid="crm-carteira">
      <div className="cp-card crm-prog">
        <div className="crm-prog-l"><span>Carteira positivada</span><b className="num" data-testid="crm-positivada">{v.positivados_pct}%</b></div>
        <div className="rt-track" role="progressbar" aria-valuemin={0} aria-valuemax={100} aria-valuenow={v.positivados_pct} aria-label="Carteira positivada"><i style={{ transform: `scaleX(${v.positivados_pct / 100})` }} /></div>
        <span className="crm-dica num">{v.positivados} de {v.carteira} clientes compraram</span>
      </div>
      <div className="cp-card crm-prog">
        <div className="crm-prog-l"><span>Carteira visitada</span><b className="num" data-testid="crm-visitada">{v.visitados_pct}%</b></div>
        <div className="rt-track" role="progressbar" aria-valuemin={0} aria-valuemax={100} aria-valuenow={v.visitados_pct} aria-label="Carteira visitada"><i style={{ transform: `scaleX(${v.visitados_pct / 100})` }} /></div>
        <span className="crm-dica num">{v.visitados} de {v.carteira} clientes visitados</span>
      </div>
      <div className="crm-duo">
        <div className="crm-mini"><small>Sem visita há 30+ dias</small><b className="num">{v.sem_visita}</b></div>
        <div className={`crm-mini ${v.sem_compra > 0 ? "ruim" : ""}`}><small>Sem compra há 45+ dias</small><b className="num">{v.sem_compra}</b></div>
      </div>
      {curtas > 0 && <p className="crm-dica">{curtas} {curtas === 1 ? "visita curta" : "visitas curtas"} no período (menos de {res.data.visita_curta_min} min).</p>}
      <div className="cp-lab"><span>Sem compra no período ({faltam.data?.total ?? 0})</span></div>
      {estadoDaLista(faltam, false) === "erro" ? <ErroCarregar q={faltam} oque="quem falta comprar" /> : faltam.data && faltam.data.items.length > 0 ? (
        <ul className="crm-itens" data-testid="crm-faltam">
          {faltam.data.items.map((c) => (
            <li key={c.cliente_id}>
              <span><b>{c.nome}</b><small>{c.dias_sem_compra == null ? "Nunca comprou" : c.dias_sem_compra === 0 ? "Comprou hoje" : `Sem compra há ${contagem(c.dias_sem_compra, "dia", "dias")}`}</small></span>
              {onAbrir && <button type="button" className="btn" onClick={() => onAbrir(c.cliente_id, c.nome)}>Ver cliente</button>}
            </li>
          ))}
        </ul>
      ) : <p className="crm-vazio">Todos os clientes da carteira compraram.</p>}
    </div>
  );
}

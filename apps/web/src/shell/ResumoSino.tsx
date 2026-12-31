// IA-03: o resumo do dia dentro do sino. Os números vêm do servidor (consultas do sistema); cada item leva «Perguntar sobre este item», que abre o
// Assistente com a pergunta pronta e o contexto do item. Carregado junto do painel do sino (chunk lazy).
import { Info, Sparkle } from "@phosphor-icons/react";
import { useQuery } from "@tanstack/react-query";
import { useNavigate } from "@tanstack/react-router";
import { abrirAssistente } from "../assistente-ia/eventos";
import { dataCurta } from "../lib/datas";
import { api, useCan } from "../lib/session";
import { Spinner } from "../ui/ui";


export function ResumoSino({ fechar, aoAbrir }: { fechar: () => void; aoAbrir?: () => void }) {
  const nav = useNavigate();
  const podeIA = useCan()("ia.usar");
  const { data, isPending, isError } = useQuery({ queryKey: ["ia-resumo", "ultimo"], queryFn: () => api.call(api.client.GET("/ia/resumo/ultimo")), staleTime: 30_000, retry: false });
  if (isPending) return <div className="sino-vazio"><Spinner /></div>;
  if (isError || !data) return null;
  return (
    <section className="resumo-sino" aria-label={`Resumo do dia ${dataCurta(data.dia)}`} data-testid="resumo-sino">
      <div className="rs-topo"><Sparkle className="ic" weight="fill" /><b>{data.previa ? "Prévia do resumo" : "Resumo do dia"} · {dataCurta(data.dia)}</b></div>
      <p className="rs-intro">{data.saudacao} {data.intro}</p>
      <div className="rs-lista">
        {data.itens.map((it) => (
          <div key={it.tipo} className="rs-item" data-testid="resumo-item" data-tipo={it.tipo}>
            <span className={`rs-dot g-${it.gravidade}`} aria-hidden />
            <div className="rs-corpo">
              <div className="rs-linha"><b>{it.titulo}</b><span className="rs-valor num">{it.valor}</span></div>
              <small>{it.texto}</small>
              {it.destaque && <small className="rs-destaque">{it.destaque}</small>}
              <div className="rs-acoes">
                <button type="button" className="btn ghost sm" onClick={() => { fechar(); nav({ to: it.rota } as never); }}>Abrir a tela</button>
                {podeIA && (
                  <button type="button" className="btn ghost sm" data-testid="resumo-perguntar" onClick={() => { aoAbrir?.(); fechar(); abrirAssistente({ pergunta: it.pergunta, contexto: `Resumo do dia · ${it.titulo}`, enviar: true }); }}>
                    <Sparkle className="ic" /> Perguntar sobre este item
                  </button>
                )}
              </div>
            </div>
          </div>
        ))}
        {data.itens.length === 0 && <p className="rs-intro">Nada exige atenção no momento.</p>}
      </div>
      <p className="rs-rodape"><Info className="ic" /><span>{data.rodape}</span></p>
    </section>
  );
}

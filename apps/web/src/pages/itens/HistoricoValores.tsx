import type { Schemas } from "@nitrous/api-client";
import { ClockCounterClockwise } from "@phosphor-icons/react";
import { useQuery } from "@tanstack/react-query";
import { useState } from "react";
import { brl, dataHoraBR } from "../../lib/format";
import { brlCusto } from "../../lib/numeros";
import { api } from "../../lib/session";
import { Curva, ORIGENS } from "../estoque/CustoLoja";
import { TabelaResponsiva } from "../../ui/ListaCartoes";
import { CorpoDaLista } from "../../ui/CorpoDaLista";
import { Empty, Tabs } from "../../ui/ui";
import type { TipoItemRota } from "./comum";

// IT-01: preço por tabela e custo ao longo do tempo (linha do tempo + curva), com quem mudou e de onde veio. Só leitura.
type Serie = Schemas["SerieValor"];

// Na ficha o primeiro registro é o do cadastro (preço de cada tabela e custo), não só «Custo inicial» como em Custo por loja.
const ORIGEM_FICHA: Record<string, string> = { ...ORIGENS, inicial: "Cadastro inicial" };

function SerieBloco({ s, custo }: { s: Serie; custo: boolean }) {
  const fmt = custo ? brlCusto : (v: string | number) => brl(v);
  const pontos = s.pontos.map((p) => ({ em: p.em, valor: p.para }));
  if (pontos.length) pontos.push({ em: new Date().toISOString(), valor: s.atual || pontos[pontos.length - 1].valor });
  const [todos, setTodos] = useState(false);
  const recentes = [...s.pontos].reverse();
  const visiveis = todos ? recentes : recentes.slice(0, 10);
  return (
    <section className="hv-serie" data-testid="hv-serie">
      <h4 className="custo-tit">
        {s.nome} <span className="muted">· agora {fmt(s.atual)}</span>
      </h4>
      <Curva pontos={pontos} titulo={`Evolução: ${s.nome}`} formato={fmt} periodo="do primeiro registro → hoje" />
      <TabelaResponsiva
        className="table-wrap"
        colunas={[
          { id: "q", label: "Data", prioridade: 1 },
          { id: "o", label: "Origem", prioridade: 1 },
          { id: "a", label: "De", prioridade: 1 },
          { id: "d", label: "Para", prioridade: 1 },
          { id: "p", label: "Por", prioridade: 2 },
        ]}
      >
        <table data-testid="hv-tabela" aria-label={`Histórico de ${s.nome}`}>
          <thead>
            <tr>
              <th>Data</th>
              <th>Origem</th>
              <th className="r">De</th>
              <th className="r">Para</th>
              <th>Por</th>
            </tr>
          </thead>
          <tbody>
            {visiveis.map((p, i) => (
              <tr key={i} data-testid="hv-ponto">
                <td>{dataHoraBR(p.em)}</td>
                <td>
                  <b>{ORIGEM_FICHA[p.origem] ?? p.origem}</b>
                  {p.detalhe && <small className="muted"> · {p.detalhe}</small>}
                </td>
                <td className="r num">{p.de ? fmt(Number(p.de)) : "—"}</td>
                <td className="r num">{fmt(Number(p.para))}</td>
                <td>
                  {p.por}
                  {p.canal === "mcp" && <small className="muted"> · agente de IA</small>}
                </td>
              </tr>
            ))}
          </tbody>
        </table>
      </TabelaResponsiva>
      {recentes.length > 10 && (
        <button type="button" className="btn" data-testid="hv-ver-mais" onClick={() => setTodos(!todos)}>
          {todos ? "Ver menos" : `Ver mais (${recentes.length - 10})`}
        </button>
      )}
    </section>
  );
}

export default function HistoricoValores({ rota, id }: { rota: TipoItemRota; id: string }) {
  const q = useQuery({ queryKey: [rota, "historico-valores", id], queryFn: () => api.call(api.client.GET(`/${rota}/{id}/historico-valores` as "/produtos/{id}/historico-valores", { params: { path: { id } } })) });
  const [vista, setVista] = useState<"precos" | "custos">("precos");
  const d = q.data;
  const series = d ? (vista === "custos" ? d.custos : d.precos) : [];
  return (
    <CorpoDaLista q={q} oque="o histórico de valores">
    <div className="hv" data-testid="historico-valores">
      <h3 style={{ margin: "16px 0 8px", fontSize: 14 }}>Preços e custo ao longo do tempo</h3>
      {d?.pode_ver_custo && (
        <Tabs
          items={[
            { value: "precos" as const, label: "Preço de venda" },
            { value: "custos" as const, label: "Custo" },
          ]}
          value={vista}
          onChange={setVista}
        />
      )}
      {d?.truncado && <p className="muted custo-nota">Exibindo apenas as alterações mais recentes de cada série.</p>}
      {series.length === 0 ? (
        <Empty icon={<ClockCounterClockwise className="ic" />} title="Ainda sem registro" text="Cada alteração de preço ou de custo aparece aqui, com o responsável e a origem." />
      ) : (
        series.map((s) => <SerieBloco key={s.id} s={s} custo={vista === "custos"} />)
      )}
    </div>
    </CorpoDaLista>
  );
}

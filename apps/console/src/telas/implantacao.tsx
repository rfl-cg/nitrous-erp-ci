import { useEffect, useState } from "react";
import { get } from "../api";
import { data, num, relativo } from "../format";
import { Card, Chip, Esqueleto, Estado, Vazio, useCarga, useDebounce } from "../ui";
import { Contato } from "./saude";
import { useFocoDepois } from "./planos-form";
import type { ClienteEmImplantacao, ImplantacaoDosClientes } from "./implantacao.tipos";
import "./saude.css";

// CD-39: em que passo cada empresa parou. Os passos são os do checklist do ERP; o console só sabe se cada um está feito.

const FILTROS = [["pendentes", "Com passos pendentes"], ["concluidas", "Implantação concluída"], ["todas", "Todas as empresas"]] as const;
type Filtro = (typeof FILTROS)[number][0];

// filtro, passo, busca, página e empresa ficam no endereço: recarregar ou voltar não os perde
const doEndereco = () => new URLSearchParams(location.hash.split("?")[1] ?? "");

export function ImplantacaoTela() {
  const [filtro, setFiltro] = useState<Filtro>(() => FILTROS.find(([v]) => v === doEndereco().get("filtro"))?.[0] ?? "pendentes");
  const [passo, setPasso] = useState(() => doEndereco().get("passo") ?? "");
  const [empresa, setEmpresa] = useState(() => doEndereco().get("empresa") ?? "");
  const [q, setQ] = useState(() => doEndereco().get("q") ?? "");
  const busca = useDebounce(q, 300);
  const [pagina, setPagina] = useState(() => Number(doEndereco().get("pagina")) || 1);
  const [alvo, setAlvo] = useState<ClienteEmImplantacao | null>(null);
  useEffect(() => {
    const p = new URLSearchParams(Object.entries({ filtro: filtro === "pendentes" ? "" : filtro, passo, q: busca, empresa, pagina: pagina > 1 ? String(pagina) : "" }).filter(([, v]) => v));
    history.replaceState(history.state, "", `#implantacao${p.size ? `?${p}` : ""}`);
  }, [filtro, passo, busca, empresa, pagina]);
  const c = useCarga(() => {
    const p = new URLSearchParams({ filtro, page: String(pagina), per_page: "25" });
    if (busca) p.set("q", busca);
    if (passo) p.set("passo", passo);
    if (empresa) p.set("empresa", empresa);
    return get<ImplantacaoDosClientes>("/plataforma/clientes/implantacao?" + p);
  }, [filtro, passo, busca, empresa, pagina], 300_000);
  const alem = !!c.dados && c.dados.page === pagina && c.dados.items.length === 0 && c.dados.total > 0;
  useEffect(() => {
    if (alem) setPagina(Math.ceil(c.dados!.total / c.dados!.per_page));
  }, [alem, c.dados]);
  const focar = useFocoDepois();
  const limpar = () => { setQ(""); setPasso(""); setPagina(1); };
  return (
    <section className="scr saude" aria-labelledby="h-implantacao">
      <div className="page-head"><div><h1 id="h-implantacao" tabIndex={-1}>Implantação das empresas</h1><p className="t2">Em que passo cada empresa em teste ou ativa parou.</p></div></div>
      <Card titulo={empresa ? "Implantação da empresa" : "Implantação por empresa"} plano acao={empresa ? <button className="btn sm" onClick={() => { setEmpresa(""); setPagina(1); }}>Ver todas as empresas</button> : undefined}>
        {empresa ? null : (
          <div className="toolbar">
            <input className="in" type="search" name="q" autoComplete="off" placeholder="Buscar empresa…" aria-label="Buscar empresa" value={q} onChange={(e) => { setQ(e.target.value); setPagina(1); }} />
            <select className="sel" aria-label="Passo em que parou" value={passo} onChange={(e) => { setPasso(e.target.value); setPagina(1); }}>
              <option value="">Todos os passos de parada</option>
              {c.dados?.paradas.map((p) => <option key={p.id} value={p.id}>{p.titulo} ({num(p.empresas)})</option>)}
              {passo && c.dados && !c.dados.paradas.some((p) => p.id === passo) ? <option value={passo}>Passo sem empresas paradas</option> : null}
            </select>
            <div className="seg" role="group" aria-label="Situação da implantação">
              {FILTROS.map(([v, rotulo]) => (
                <button key={v} type="button" aria-pressed={filtro === v} onClick={() => { setFiltro(v); setPagina(1); }}>
                  {rotulo}{c.dados ? ` (${num(v === "pendentes" ? c.dados.pendentes : v === "concluidas" ? c.dados.concluidas : c.dados.pendentes + c.dados.concluidas)})` : ""}
                </button>
              ))}
            </div>
          </div>
        )}
        <Estado c={c} linhas={5}>{(d) => d.items.length === 0 && d.total > 0 ? <div className="card-b"><Esqueleto linhas={5} /></div> : d.items.length === 0 ? (
          <div className="card-b">
            <Vazio titulo={busca || passo ? "Nenhuma empresa encontrada" : empresa ? "Empresa fora da implantação" : filtro === "concluidas" ? "Nenhuma implantação concluída" : filtro === "todas" ? "Nenhuma empresa em implantação" : "Nenhuma empresa com passo pendente"}
              texto={busca || passo ? "Altere a busca ou o passo." : empresa ? "A implantação mostra apenas empresas em teste ou ativas." : "As empresas em teste ou ativas aparecem aqui."}>
              {busca || passo ? <button className="btn sm" onClick={limpar}>Limpar filtros</button> : null}
            </Vazio>
          </div>
        ) : (
          <>
            <div className="tw stack cartoes-largos">
              <table className="tbl-cards">
                <thead><tr><th>Empresa</th><th>Passos concluídos</th><th>Passo em que parou</th><th>Passos pendentes</th><th>Último contato</th><th><span className="sr">Ações</span></th></tr></thead>
                <tbody>{d.items.map((e) => (
                  <tr key={e.empresa_id}>
                    <td><b className="saude-nome">{e.empresa}</b><span className="sub">{e.situacao === "teste" ? "Em teste" : "Ativa"} · cadastro em {data(e.criada_em)}</span></td>
                    <td data-l="Passos concluídos" className="num">{e.feitos} de {e.total}</td>
                    <td data-l="Passo em que parou">{e.parou_em ? <Chip tom="warn">{e.parou_em}</Chip> : <Chip tom="ok">Concluída</Chip>}</td>
                    <td data-l="Passos pendentes" className="largo">{e.passos.filter((p) => !p.feito).map((p) => p.titulo).join(" · ") || "Nenhum"}</td>
                    <td data-l="Último contato">{e.ultimo_contato_em ? relativo(e.ultimo_contato_em) : "Nenhum"}</td>
                    <td className="largo"><button className="btn sm" aria-label={`Registrar contato com ${e.empresa}`} onClick={() => setAlvo(e)}>Registrar contato</button></td>
                  </tr>
                ))}</tbody>
              </table>
            </div>
            {d.total > d.per_page ? (
              <div className="pager">
                <span className="grow num">Página {d.page} de {Math.ceil(d.total / d.per_page)}</span>
                <button className="btn sm" disabled={d.page <= 1} onClick={() => setPagina(d.page - 1)}>Anterior</button>
                <button className="btn sm" disabled={d.page * d.per_page >= d.total} onClick={() => setPagina(d.page + 1)}>Próxima</button>
              </div>
            ) : null}
          </>
        )}</Estado>
      </Card>
      <p className="note nota-rodape">Os passos e os critérios são os do checklist de implantação do ERP. A ajuda dada fica no histórico de contatos da empresa, o mesmo da tela «Saúde dos clientes». Nenhuma mensagem é enviada.</p>
      {alvo ? <Contato empresa={alvo} fechar={() => setAlvo(null)} feito={() => { setAlvo(null); c.recarregar(); focar("h-implantacao"); }} /> : null}
    </section>
  );
}

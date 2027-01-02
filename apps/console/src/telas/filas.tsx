import { useState } from "react";
import { get, post } from "../api";
import { dataHora, num, relativo } from "../format";
import type { FilaEmpresa, FilasPlataforma, ReprocessarSaida } from "../tipos";
import { Card, Chip, Estado, Kpi, Vazio, useCarga, useToast, type Tom } from "../ui";
import { ModalMotivo } from "./motivo";
import { useAcesso } from "../acesso";

const SITUACAO: Record<string, Tom> = { ok: "ok", atencao: "warn", critico: "bad" };
const ROTULO: Record<string, string> = { ok: "Em dia", atencao: "Atrasada", critico: "Com erro" };

type Alvo = { fila: string; nome: string; empresa?: FilaEmpresa };

export function FilasTela() {
  const { dono } = useAcesso();
  const c = useCarga(() => get<FilasPlataforma>("/plataforma/filas"), [], 60_000);
  const [alvo, setAlvo] = useState<Alvo | null>(null);
  const toast = useToast();
  const reprocessavel = (fila: string) => c.dados?.filas.find((f) => f.fila === fila)?.reprocessavel ?? false;
  return (
    <section className="scr" aria-labelledby="h-filas">
      <div className="page-head"><div><div className="eyebrow">Acompanhamento de tarefas paradas</div><h1 id="h-filas">Filas e tarefas</h1></div></div>
      <Estado c={c} linhas={6}>{(f) => (
        <>
          <div className="grid kpis">
            <Kpi rotulo="Aguardando" valor={num(f.pendentes)} sub="em todas as filas" />
            <Kpi rotulo="Com erro" valor={num(f.com_erro)} sub="parados até uma ação manual" />
            <Kpi rotulo="Filas com problema" valor={num(f.filas.filter((x) => x.situacao !== "ok").length)} sub={`de ${f.filas.length}`} />
            <Kpi rotulo="Empresas afetadas" valor={num(new Set(f.empresas.filter((e) => e.com_erro > 0).map((e) => e.empresa_id)).size)} />
          </div>
          <Card titulo="Filas" sub="apenas contagens e datas, sem o conteúdo" plano>
            <div className="tw stack"><table className="tbl-cards">
              <thead><tr><th>Fila</th><th>Aguardando</th><th>Com erro</th><th>Mais antigo</th><th>Última execução</th><th>Situação</th><th aria-label="Ações"></th></tr></thead>
              <tbody>{f.filas.map((x) => (
                <tr key={x.fila}>
                  <td><b>{x.nome}</b>{x.porque_nao ? <span className="sub">{x.porque_nao}</span> : null}</td>
                  <td data-l="Aguardando" className="num">{num(x.pendentes)}</td>
                  <td data-l="Com erro" className="num">{num(x.com_erro)}</td>
                  <td data-l="Mais antigo" className="x">{x.mais_antigo_em ? relativo(x.mais_antigo_em) : "—"}</td>
                  <td data-l="Última execução" className="x">{x.ultima_execucao_em ? relativo(x.ultima_execucao_em) : "—"}</td>
                  <td data-l="Situação"><Chip tom={SITUACAO[x.situacao]}>{ROTULO[x.situacao]}</Chip></td>
                  <td>{dono && x.reprocessavel && x.com_erro > 0 ? <button className="btn sm" aria-label={`Reprocessar ${x.nome}`} onClick={() => setAlvo({ fila: x.fila, nome: x.nome })}>Reprocessar</button> : null}</td>
                </tr>
              ))}</tbody>
            </table></div>
          </Card>
          <Card titulo="Por empresa" sub="empresas com fila aguardando ou com erro" plano>
            {f.empresas.length === 0 ? <div style={{ padding: "0 16px 16px" }}><Vazio titulo="Nenhuma fila parada" texto="Nenhuma empresa tem item aguardando ou com erro no momento." /></div> : (
              <div className="tw stack"><table className="tbl-cards">
                <thead><tr><th>Empresa</th><th>Fila</th><th>Aguardando</th><th>Com erro</th><th aria-label="Ações"></th></tr></thead>
                <tbody>{f.empresas.map((e, k) => (
                  <tr key={k}>
                    <td><b>{e.empresa}</b></td>
                    <td data-l="Fila">{f.filas.find((x) => x.fila === e.fila)?.nome ?? e.fila}</td>
                    <td data-l="Aguardando" className="num">{num(e.pendentes)}</td>
                    <td data-l="Com erro" className="num">{num(e.com_erro)}</td>
                    <td>{dono && reprocessavel(e.fila) && e.com_erro > 0 ? <button className="btn sm" aria-label={`Reprocessar ${e.empresa}`} onClick={() => setAlvo({ fila: e.fila, nome: f.filas.find((x) => x.fila === e.fila)?.nome ?? e.fila, empresa: e })}>Reprocessar</button> : null}</td>
                  </tr>
                ))}</tbody>
              </table></div>
            )}
          </Card>
          <Card titulo="Tarefas agendadas" plano>
            <ul className="list">{f.tarefas.map((t) => (
              <li className="li" key={t.nome}>
                <div className="mid"><b>{t.nome}</b><span>{t.detalhe} · última: {t.ultima_execucao_em ? dataHora(t.ultima_execucao_em) : "nunca"}</span></div>
                <Chip tom={SITUACAO[t.situacao]}>{t.situacao === "ok" ? "Em execução" : "Sem execução recente"}</Chip>
              </li>
            ))}</ul>
          </Card>
          <p className="note">{f.nota}</p>
          {alvo ? (
            <ModalMotivo id="m-reproc" titulo={alvo.empresa ? `Reprocessar ${alvo.empresa.empresa}` : "Reprocessar fila"} botao="Reprocessar" fechar={() => setAlvo(null)}
              texto={<>Devolve à fila os itens com erro de «{alvo.nome}»{alvo.empresa ? ` de ${alvo.empresa.empresa}` : " de todas as empresas (até 500 por vez)"}. Uma mensagem só retorna à fila se for das últimas 24 h e se nenhuma tentativa tiver chamado o provedor; as demais não são repetidas, para evitar envio em duplicidade ao cliente.{alvo.fila === "webhooks" ? " Um webhook reprocessado pode ser entregue novamente: o sistema da empresa deve tolerar entrega repetida (pelo menos uma vez)." : ""}</>}
              aoConfirmar={async (motivo) => {
                const r = await post<ReprocessarSaida>("/plataforma/filas/reprocessar", { fila: alvo.fila, ...(alvo.empresa ? { empresa_id: alvo.empresa.empresa_id } : {}), motivo });
                toast(`${num(r.reprocessados)} item(ns) devolvido(s) à fila${r.ignorados ? ` · ${num(r.ignorados)} não repetido(s)` : ""}`);
                setAlvo(null);
                c.recarregar();
              }} />
          ) : null}
        </>
      )}</Estado>
    </section>
  );
}

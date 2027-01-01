import { msgErro } from "../lib/erro";
import { acaoConflitoDeEdicao } from "../lib/versao-edicao";
import "./fechamento.css";
import { ApiError } from "@nitrous/api-client";
import { useQuery, useQueryClient } from "@tanstack/react-query";
import { useState } from "react";
import { api, useCan } from "../lib/session";
import { Field, Input, InputInteiro, Select, Spinner, useToast } from "../ui/ui";
import { AvisoAtualizar, ErroCarregar, estadoDaLista } from "../ui/ErroCarregar";
import { Head } from "./Configuracoes";
import { fmtDataHoraCurta, fmtDiaISO as dia } from "../lib/datas";
import { usePerguntaNoCelular } from "./secoesNoCelular";

type Area = "vendas" | "compras" | "financeiro" | "estoque";

const areas: { area: Area; titulo: string; texto: string }[] = [
  { area: "vendas", titulo: "Vendas", texto: "Criar, editar, alterar a situação, excluir e gerar venda de pedidos com data até o fechamento." },
  { area: "compras", titulo: "Compras", texto: "Criar, editar, alterar a situação e excluir compras com data de emissão até o fechamento." },
  { area: "financeiro", titulo: "Financeiro", texto: "Criar, editar, cancelar, excluir, dar baixa e estornar lançamentos com data até o fechamento." },
  { area: "estoque", titulo: "Estoque", texto: "Movimentos de estoque de documentos até o fechamento e ajustes, zerar e transferências feitos nesta data." },
];

const quando = (iso: string) => fmtDataHoraCurta(iso);

export function Fechamento() {
  const toast = useToast();
  const qc = useQueryClient();
  const can = useCan();
  const pergunta = usePerguntaNoCelular();
  const podeDefinir = can("config.fechamento");
  const podeExcecao = can("config.fechamento.excecao");
  const consulta = useQuery({ queryKey: ["fechamento"], queryFn: () => api.call(api.client.GET("/config/fechamento")) });
  const { data, isPending } = consulta;
  const [datas, setDatas] = useState<Partial<Record<Area, { valor: string; versao: string }>>>({});
  const [erro, setErro] = useState("");
  const [exc, setExc] = useState({ area: "vendas", minutos: "60", motivo: "" });

  async function rodar(fn: () => Promise<unknown>, ok: string) {
    setErro("");
    try {
      await fn();
      await qc.invalidateQueries({ queryKey: ["fechamento"] });
      toast(ok);
    } catch (e) {
      if (e instanceof ApiError) {
        const acao = acaoConflitoDeEdicao(e);
        if (acao) {
          toast(e.message, "erro", acao);
          return;
        }
      }
      setErro(msgErro(e, "Não foi possível concluir."));
    }
  }
  const tituloDe = (area: string) => areas.find((a) => a.area === area)?.titulo ?? area;
  const definir = async (area: Area, ate: string) => {
    const nome = tituloDe(area);
    if (!(await pergunta.perguntar(ate ? `Fechar o período de ${nome}?` : `Reabrir o período de ${nome}?`, ate ? `Ninguém da empresa poderá alterar documentos de ${nome} até ${dia(ate)}.` : `Todas as pessoas da empresa voltam a poder alterar documentos de ${nome} anteriores.`, ate ? "Fechar período" : "Reabrir período"))) return;
    await rodar(async () => {
    await api.call(api.client.PUT("/config/fechamento", { body: { area, bloqueado_ate: ate, versao: datas[area]?.versao ?? data?.atualizado_em } }));
    setDatas({});
  }, ate ? "Período fechado." : "Período reaberto.");
  };
  const abrirExcecao = async () => {
    if (!(await pergunta.perguntar("Abrir exceção no período fechado?", `Você poderá lançar em ${tituloDe(exc.area)} por ${Number(exc.minutos) || 60} minutos, mesmo com o período fechado.`, "Liberar exceção"))) return;
    await rodar(async () => {
      await api.call(api.client.POST("/config/fechamento/excecoes", { body: { area: exc.area as Area, minutos: Number(exc.minutos) || 60, motivo: exc.motivo } }));
      setExc({ ...exc, motivo: "" });
    }, "Exceção aberta para você.");
  };
  const revogar = async (id: string, quem: string) => {
    if (!(await pergunta.perguntar("Encerrar a exceção?", `${quem} deixa de lançar no período fechado.`, "Encerrar exceção"))) return;
    await rodar(() => api.call(api.client.DELETE("/config/fechamento/excecoes/{id}", { params: { path: { id } } })), "Exceção encerrada.");
  };

  return (
    <div className="fechamento">
      <Head titulo="Fechamento de período" />
      {pergunta.node}
      <p className="muted fech-intro">Defina a data até a qual cada área está fechada. Até essa data, nenhum documento pode ser criado, alterado, estornado ou excluído. Sem data, a área permanece aberta.</p>
      {erro && <div className="fech-erro" role="alert">{erro}</div>}
      {isPending && <Spinner />}
      <AvisoAtualizar q={consulta} />
      {estadoDaLista(consulta, false) === "erro" && <ErroCarregar q={consulta} oque="o fechamento" />}
      {data && (
        <>
          {areas.map((a) => {
            const atual = data.bloqueios.find((b) => b.area === a.area);
            const dataLocal = datas[a.area]?.valor ?? atual?.bloqueado_ate ?? "";
            return (
              <section key={a.area} className="fech-card reveal" aria-label={a.titulo}>
                <div>
                  <b>{a.titulo}</b>
                  <small>{a.texto}</small>
                  <small className="fech-estado" data-testid={`fech-estado-${a.area}`}>{atual?.bloqueado_ate ? `Fechado até ${dia(atual.bloqueado_ate)}` : "Aberto"}</small>
                </div>
                {podeDefinir && (
                  <div className="fech-acoes">
                    <Field label="Fechar até" className="fech-data">
                      <Input type="date" max={data.hoje} value={dataLocal} onChange={(e) => setDatas({
                        ...datas,
                        [a.area]: e.target.value === (atual?.bloqueado_ate ?? "") ? undefined : { valor: e.target.value, versao: datas[a.area]?.versao ?? data.atualizado_em },
                      })} aria-label={`Fechar ${a.titulo} até`} />
                    </Field>
                    <button className="btn primary" onClick={() => definir(a.area, dataLocal)} disabled={!dataLocal || dataLocal === atual?.bloqueado_ate}>
                      Fechar
                    </button>
                    {atual?.bloqueado_ate && (
                      <button className="btn ghost" onClick={() => definir(a.area, "")}>
                        Reabrir
                      </button>
                    )}
                  </div>
                )}
              </section>
            );
          })}
          <h3 className="fech-sub">Exceções</h3>
          {podeExcecao && (
            <section className="fech-card reveal" aria-label="Abrir exceção">
              <div>
                <b>Abrir exceção para mim</b>
                <small>Libera temporariamente lançamentos em período fechado. Cada uso fica registrado no histórico.</small>
              </div>
              <div className="fech-acoes">
                <Field label="Área">
                  <Select value={exc.area} onChange={(e) => setExc({ ...exc, area: e.target.value })} options={areas.map((a) => ({ value: a.area, label: a.titulo }))} />
                </Field>
                <Field label="Minutos" className="fech-min">
                  <InputInteiro min={5} max={1440} value={exc.minutos === "" ? null : Number(exc.minutos)} onChange={(n) => setExc({ ...exc, minutos: n === null ? "" : String(n) })} />
                </Field>
                <Field label="Motivo" className="fech-motivo">
                  <Input value={exc.motivo} maxLength={300} onChange={(e) => setExc({ ...exc, motivo: e.target.value })} />
                </Field>
                <button className="btn primary" onClick={abrirExcecao} disabled={!exc.motivo.trim()}>
                  Abrir exceção
                </button>
              </div>
            </section>
          )}
          {data.excecoes.length === 0 ? (
            <p className="muted">Nenhuma exceção nos últimos 30 dias.</p>
          ) : (
            <ul className="fech-lista">
              {data.excecoes.map((e) => (
                <li key={e.id} className="fech-exc">
                  <div>
                    <b>{areas.find((a) => a.area === e.area)?.titulo}</b> para {e.usuario_nome}
                    <small>
                      {e.motivo} · aberta por {e.criada_por} em {quando(e.criada_em)}
                    </small>
                    <small>{e.ativa ? `Válida até ${quando(e.ate)}` : "Encerrada"}</small>
                  </div>
                  {e.ativa && podeExcecao && (
                    <button className="btn ghost" onClick={() => revogar(e.id, e.usuario_nome)}>
                      Encerrar
                    </button>
                  )}
                </li>
              ))}
            </ul>
          )}
        </>
      )}
    </div>
  );
}

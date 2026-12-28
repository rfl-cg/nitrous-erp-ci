import { msgErroSimples } from "../../lib/erro";
import { ApiError, type Schemas } from "@nitrous/api-client";
import { TabelaResponsiva } from "../../ui/ListaCartoes";
import { ErroApoio, ErroCarregar, estadoDaLista } from "../../ui/ErroCarregar";
import { ArrowLeft, CheckCircle, CloudArrowUp } from "@phosphor-icons/react";
import { useQuery, useQueryClient } from "@tanstack/react-query";
import { Link } from "@tanstack/react-router";
import { useState } from "react";
import { brl, contagem, dataHoraBR, plural } from "../../lib/format";
import { api } from "../../lib/session";
import { AreaDeSoltar } from "../../ui/AreaDeSoltar";
import { Empty, Field, Select, Spinner, useConfirm, useToast, ThAcoes } from "../../ui/ui";
import { AvisoHomologacao, BancosCompativeis, ComoFunciona, useFormasBoleto } from "./boletoComum";
import { dataBRd, FinTabs, OQUE } from "./comum";
import { n2, parseNum } from "../../lib/numeros";

type Retorno = Schemas["BoletoRetorno"];
type Linha = Schemas["BoletoRetornoItem"];
type Edicao = { baixar: boolean; data: string; juros: string; desconto: string; tarifa: string };

const OCORRENCIA: Record<string, { rotulo: string; cor: string }> = {
  liquidada: { rotulo: "Pago", cor: "verde" },
  confirmada: { rotulo: "Entrada confirmada", cor: "azul" },
  rejeitada: { rotulo: "Rejeitado", cor: "vermelho" },
  baixada: { rotulo: "Baixado pelo banco", cor: "cinza" },
  protestada: { rotulo: "Protestado", cor: "laranja" },
  outra: { rotulo: "Outra ocorrência", cor: "cinza" },
};
const RESULTADO: Record<string, string> = {
  pendente: "",
  baixado: "Baixado",
  atualizado: "Boleto atualizado",
  ignorado: "Sem efeito",
  nao_encontrado: "Boleto não encontrado",
  ja_baixado: "Já estava baixado",
  erro: "Não baixado",
};

const FORMATOS = ".ret,.txt,.crt,.sai,.rst,.ced,.r02,.r03";

function edicaoInicial(l: Linha): Edicao {
  // pago a menos é baixa parcial e já vem marcado; só o pago a mais espera a conferência
  return { baixar: l.acao === "baixar" && Number(l.diferenca) <= 0, data: l.data_ocorrencia || l.data_credito || "", juros: n2(l.juros), desconto: n2(l.desconto), tarifa: n2(l.tarifa) };
}

/** Valor pago pelo cliente menos o que o boleto valia com os juros e descontos conferidos. */
function diferencaDe(l: Linha, e: Edicao) {
  return parseNum(l.valor_pago) - (parseNum(l.saldo) + (parseNum(e.juros) || 0) - (parseNum(e.desconto) || 0));
}

export function BoletoRetorno() {
  const toast = useToast();
  const qc = useQueryClient();
  const { confirm, node } = useConfirm();
  const formas = useFormasBoleto();
  const [forma, setForma] = useState("");
  const [arquivo, setArquivo] = useState<File | null>(null);
  const [ocupado, setOcupado] = useState(false);
  const [erros, setErros] = useState<Record<string, string>>({});
  const [ret, setRet] = useState<Retorno | null>(null);
  const [ed, setEd] = useState<Record<string, Edicao>>({});

  const abrir = (r: Retorno) => {
    setRet(r);
    setEd(Object.fromEntries(r.itens.map((l) => [l.id, edicaoInicial(l)])));
  };
  const carregar = async () => {
    const e: Record<string, string> = {};
    if (!forma) e.forma = "Selecione a forma de pagamento dos boletos.";
    if (!arquivo) e.arquivo = "Selecione o arquivo de retorno do banco.";
    setErros(e);
    if (Object.keys(e).length || !arquivo) return;
    setOcupado(true);
    try {
      const r = await api.upload<Retorno>(`/financeiro/boletos/retornos?forma_pagamento_id=${forma}`, arquivo, arquivo.name);
      abrir(r);
      if (r.reimportado_de) toast("Este arquivo já estava em conferência: prossiga a conferência.");
    } catch (err) {
      setErros({ arquivo: (err instanceof ApiError && err.fields.arquivo) || msgErroSimples(err, "Não foi possível ler o arquivo.") });
    } finally {
      setOcupado(false);
    }
  };

  const itens = ret?.itens ?? [];
  const marcados = itens.filter((l) => ed[l.id]?.baixar);
  const totalMarcado = marcados.reduce((s, l) => s + parseNum(l.valor_pago), 0);
  const mudar = (id: string, p: Partial<Edicao>) => setEd({ ...ed, [id]: { ...ed[id], ...p } });

  const aplicar = async () => {
    if (!ret) return;
    if (!(await confirm(`Baixar ${marcados.length} ${plural(marcados.length, "boleto", "boletos")}?`, "Cada pagamento é baixado no recebimento, com a data, os juros, o desconto e a tarifa conferidos aqui. As confirmações e rejeições do banco também são aplicadas aos boletos.", "Baixar"))) return;
    setOcupado(true);
    try {
      const r = await api.call(
        api.client.POST("/financeiro/boletos/retornos/{id}/aplicar", {
          params: { path: { id: ret.id } },
          body: { itens: marcados.map((l) => ({ id: l.id, baixar: true, data: ed[l.id].data || undefined, juros: ed[l.id].juros, desconto: ed[l.id].desconto, tarifa: ed[l.id].tarifa })) },
        }),
      );
      abrir(r);
      qc.invalidateQueries({ queryKey: ["boletos"] });
      qc.invalidateQueries({ queryKey: ["receber"] }); // chave-dinamica: [tipo, "lista", …] em financeiro/Lancamentos.tsx
      toast(`${contagem(r.baixados, "baixado", "baixados")} · ${r.atualizados} ${plural(r.atualizados, "boleto atualizado", "boletos atualizados")}`);
    } catch (err) {
      toast(msgErroSimples(err), "erro");
    } finally {
      setOcupado(false);
    }
  };
  const descartar = async () => {
    if (!ret) return;
    if (ret.baixados + ret.atualizados > 0) return setRet(null);
    if (!(await confirm("Descartar esta conferência?", "Nenhuma baixa foi registrada. O arquivo pode ser carregado novamente depois.", "Descartar", true))) return;
    try {
      await api.call(api.client.DELETE("/financeiro/boletos/retornos/{id}", { params: { path: { id: ret.id } } }));
      qc.invalidateQueries({ queryKey: ["boletos", "retornos"] });
      setRet(null);
      setArquivo(null);
    } catch (err) {
      toast(msgErroSimples(err), "erro");
    }
  };
  const concluido = ret?.status === "processado";

  return (
    <>
      <div className="page-head fin-cab reveal">
        <div>
          <div className="eyebrow">
            <Link to="/financeiro/boletos" className="back">
              <ArrowLeft className="ic sm" /> Boletos emitidos
            </Link>
          </div>
          <h1>Importar retorno</h1>
          <div className="sub">Arquivo devolvido pelo banco com as ocorrências dos boletos.</div>
        </div>
      </div>
      <FinTabs />
      <div className="bol-pagina">
        <div>
          {!ret && (
            <>
              <section className="fsec reveal">
                <header>
                  <h2>Envie o arquivo de retorno do banco</h2>
                  <p>Selecione a forma de pagamento dos boletos e o arquivo gerado pelo banco.</p>
                </header>
                <ErroApoio consultas={[[formas.consulta, OQUE.formas]]} />
                <div className="fgrid g4">
                  <Field label="Forma de pagamento" req error={erros.forma}>
                    <Select value={forma} onChange={(e) => setForma(e.target.value)} placeholder="Selecione" options={formas.data.map((f) => ({ value: f.id, label: f.nome }))} data-testid="retorno-forma" />
                  </Field>
                </div>
                <AreaDeSoltar className="dropzone" classeSobre="over" style={{ marginTop: 14 }} aceita={FORMATOS} onArquivos={(f) => setArquivo(f[0] ?? null)} testidArquivo="retorno-arquivo">
                  <CloudArrowUp className="ic" style={{ width: 28, height: 28 }} />
                  <div>
                    <b>{arquivo ? arquivo.name : "Solte o arquivo aqui ou clique para selecionar"}</b>
                    <small>Formatos aceitos: .RET, .TXT, .CRT, .SAI, .RST, .CED, .R02 e .R03</small>
                  </div>
                </AreaDeSoltar>
                {erros.arquivo && (
                  <small className="err" role="alert" data-testid="retorno-erro">
                    {erros.arquivo}
                  </small>
                )}
                <div className="acts" style={{ display: "flex", gap: 8, justifyContent: "flex-end", marginTop: 12 }}>
                  <Link to="/financeiro/boletos" className="btn ghost">
                    Cancelar
                  </Link>
                  <button className="btn primary" onClick={carregar} disabled={ocupado} data-testid="retorno-carregar">
                    Carregar
                  </button>
                </div>
              </section>
              <HistoricoRetornos onAbrir={abrir} />
            </>
          )}

          {ret && (
            <section className="fsec reveal bol-conf" data-testid="retorno-conferencia">
              <header>
                <h2>{concluido ? "Retorno processado" : "Confira e dê baixa"}</h2>
                <p>
                  Arquivo {ret.arquivo_nome} · {ret.banco_nome} {ret.formato.replace("cnab", "CNAB ")} · {ret.ocorrencias} {plural(ret.ocorrencias, "ocorrência", "ocorrências")}
                  {ret.data_arquivo ? ` · gerado em ${dataBRd(ret.data_arquivo)}` : ""}. Revise data, tarifa, juros e desconto de cada boleto pago e baixe todos de uma só vez.
                </p>
              </header>
              <AvisoHomologacao texto={ret.aviso} />
              <div className="table-wrap">
                <table aria-label={concluido ? "Retorno processado" : "Confira e dê baixa"}>
                  <thead>
                    <tr>
                      <ThAcoes style={{ width: 36 }} rotulo="Selecionar" />
                      <th>Boleto</th>
                      <th>Cliente</th>
                      <th>Venc.</th>
                      <th className="r">Valor</th>
                      <th>Ocorrência</th>
                      <th>Pago em</th>
                      <th className="r">Juros</th>
                      <th className="r">Desconto</th>
                      <th className="r">Tarifa</th>
                      <th className="r">Diferença</th>
                      <th>Resultado</th>
                    </tr>
                  </thead>
                  <tbody>
                    {itens.map((l) => {
                      const e = ed[l.id] ?? edicaoInicial(l);
                      const pode = l.acao === "baixar" && !concluido;
                      const dif = diferencaDe(l, e);
                      const oc = OCORRENCIA[l.tipo] ?? OCORRENCIA.outra;
                      return (
                        <tr key={l.id} data-testid="linha-retorno" data-tipo={l.tipo}>
                          <td>
                            <input type="checkbox" disabled={!pode} checked={!!e.baixar && pode} onChange={(x) => mudar(l.id, { baixar: x.target.checked })} aria-label={`Baixar boleto ${l.boleto_nosso_numero || l.nosso_numero}`} />
                          </td>
                          <td className="mono">{l.boleto_nosso_numero || l.nosso_numero}</td>
                          <td>
                            {l.cliente || <span className="muted">—</span>}
                            {l.lancamento_numero > 0 && <small className="muted"> · recebimento nº {l.lancamento_numero}</small>}
                          </td>
                          <td className="num">{dataBRd(l.vencimento)}</td>
                          <td className="r num">{brl(l.valor_titulo)}</td>
                          <td>
                            <span className={`status sit-${oc.cor}`}>{oc.rotulo}</span>
                            {l.motivo && <small className="muted" style={{ display: "block" }}>{l.motivo}</small>}
                          </td>
                          <td>{pode ? <input className="cell data" type="date" value={e.data} onChange={(x) => mudar(l.id, { data: x.target.value })} aria-label="Pago em" /> : l.tipo === "liquidada" ? dataBRd(l.data_ocorrencia) : "—"}</td>
                          <td className="r">{pode ? <input className="cell" inputMode="decimal" value={e.juros} onChange={(x) => mudar(l.id, { juros: x.target.value })} aria-label="Juros" /> : l.tipo === "liquidada" ? brl(l.juros) : "—"}</td>
                          <td className="r">{pode ? <input className="cell" inputMode="decimal" value={e.desconto} onChange={(x) => mudar(l.id, { desconto: x.target.value })} aria-label="Desconto" /> : l.tipo === "liquidada" ? brl(l.desconto) : "—"}</td>
                          <td className="r">{pode ? <input className="cell" inputMode="decimal" value={e.tarifa} onChange={(x) => mudar(l.id, { tarifa: x.target.value })} aria-label="Tarifa" /> : l.tipo === "liquidada" ? brl(l.tarifa) : "—"}</td>
                          <td className={`r num ${pode ? (Math.abs(dif) < 0.005 ? "bol-dif-ok" : "bol-dif-mau") : ""}`}>{pode ? n2(dif) : "—"}</td>
                          <td>
                            {l.resultado !== "pendente" ? <b>{RESULTADO[l.resultado]}</b> : l.acao === "atualizar" ? <span className="muted">Atualiza o boleto</span> : <span className="muted">—</span>}
                            {pode && dif <= -0.005 && (
                              <span className="bol-aviso-linha" data-testid="baixa-parcial">
                                Baixa parcial: ficam {brl(-dif)} em aberto
                              </span>
                            )}
                            {(l.mensagem || l.aviso) && <span className="bol-aviso-linha">{l.mensagem || l.aviso}</span>}
                          </td>
                        </tr>
                      );
                    })}
                  </tbody>
                </table>
              </div>
              <div className="bol-tot">
                <span data-testid="retorno-marcados">{concluido ? `${contagem(ret.baixados, "baixado", "baixados")} · ${ret.atualizados} ${plural(ret.atualizados, "atualizado", "atualizados")}` : `${marcados.length} ${plural(marcados.length, "boleto marcado", "boletos marcados")} para baixa`}</span>
                {!concluido && <b>{brl(totalMarcado)}</b>}
              </div>
              {!concluido && (
                <ul className="bol-regras">
                  <li>
                    <b>Pago:</b> baixa o recebimento do boleto, com juros, desconto e tarifa informados pelo banco.
                  </li>
                  <li>
                    <b>Pago a menos:</b> é baixa parcial: o boleto fica pago e o restante continua em aberto no recebimento. <b>Pago a mais</b> fica desmarcado até você conferir.
                  </li>
                  <li>
                    <b>Entrada confirmada, rejeitado, baixado e protestado:</b> só atualiza a situação do boleto; não baixa nada.
                  </li>
                  <li>
                    <b>Não encontrado:</b> não é incluído e exibe o aviso.
                  </li>
                </ul>
              )}
              <div className="acts" style={{ display: "flex", gap: 8, justifyContent: "flex-end", marginTop: 12 }}>
                <button className="btn ghost" onClick={descartar} data-testid="retorno-voltar">
                  {ret.baixados + ret.atualizados > 0 || concluido ? "Fechar" : "Descartar"}
                </button>
                {!concluido && (
                  <button className="btn primary" disabled={ocupado} onClick={aplicar} data-testid="retorno-baixar">
                    <CheckCircle className="ic" />
                    Baixar {marcados.length} {plural(marcados.length, "boleto", "boletos")}
                  </button>
                )}
              </div>
            </section>
          )}
        </div>
        <ComoFunciona
          titulo="Veja como funciona"
          texto="Do internet banking à baixa dos boletos em três passos."
          passos={[
            ["Gere o arquivo de retorno", "No internet banking, baixe o retorno da cobrança (normalmente .RET)."],
            ["Envie o arquivo aqui", "Selecione a forma de pagamento dos boletos liquidados pelo banco."],
            ["Confira e dê baixa", "Revise data, tarifa, juros e desconto de cada boleto pago e baixe todos de uma só vez."],
          ]}
          nota={
            <>
              <b>Boleto simples</b>, arquivos <b>CNAB 240 e CNAB 400</b>. O mesmo arquivo nunca baixa duas vezes. <BancosCompativeis />
            </>
          }
        />
      </div>
      {node}
    </>
  );
}

function HistoricoRetornos({ onAbrir }: { onAbrir: (r: Retorno) => void }) {
  const toast = useToast();
  const lista = useQuery({ queryKey: ["boletos", "retornos"], queryFn: () => api.call(api.client.GET("/financeiro/boletos/retornos", { params: { query: { per_page: 10 } } })) });
  const estado = estadoDaLista(lista, !lista.data?.items.length);
  if (estado === "carregando") return <Spinner />;
  if (estado === "erro") {
    return (
      <section className="fsec reveal">
        <header>
          <h2>Retornos importados</h2>
        </header>
        <ErroCarregar q={lista} oque="os retornos importados" />
      </section>
    );
  }
  if (estado === "vazio" || !lista.data) return null;
  const abrir = async (id: string) => {
    try {
      onAbrir(await api.call(api.client.GET("/financeiro/boletos/retornos/{id}", { params: { path: { id } } })));
    } catch (e) {
      toast(msgErroSimples(e), "erro");
    }
  };
  return (
    <section className="fsec reveal">
      <header>
        <h2>Retornos importados</h2>
        <p>Abra uma conferência pendente ou consulte o resultado de um retorno.</p>
      </header>
      {lista.data.items.length === 0 ? (
        <Empty title="Nenhum retorno" />
      ) : (
        <TabelaResponsiva rotulo="Retornos importados" className="table-wrap" colunas={[{ id: "arquivo", label: "Arquivo", prioridade: 1 }, { id: "forma", label: "Forma de pagamento", prioridade: 2 }, { id: "importado", label: "Importado em", prioridade: 1 }, { id: "ocorrencias", label: "Ocorrências", prioridade: 2 }, { id: "baixados", label: "Baixados", prioridade: 2 }, { id: "situacao", label: "Situação", prioridade: 1 }, { id: "acoes", label: "Ações", prioridade: 1, papel: "acoes" }]}>
          <table>
            <thead>
              <tr>
                <th>Arquivo</th>
                <th>Forma de pagamento</th>
                <th>Importado em</th>
                <th className="r">Ocorrências</th>
                <th className="r">Baixados</th>
                <th>Situação</th>
                <ThAcoes />
              </tr>
            </thead>
            <tbody>
              {lista.data.items.map((r) => (
                <tr key={r.id} data-testid="linha-retorno-importado">
                  <td className="mono">{r.arquivo_nome}</td>
                  <td>{r.forma_nome}</td>
                  <td className="num">{dataHoraBR(r.criado_em)}</td>
                  <td className="r num">{r.ocorrencias}</td>
                  <td className="r num">{r.baixados}</td>
                  <td>{r.status === "processado" ? <span className="status sit-verde">Processado</span> : <span className="status sit-amarelo">Em conferência</span>}</td>
                  <td>
                    <button className="btn ghost" onClick={() => abrir(r.id)}>
                      {r.status === "processado" ? "Ver" : "Conferir"}
                    </button>
                  </td>
                </tr>
              ))}
            </tbody>
          </table>
        </TabelaResponsiva>
      )}
    </section>
  );
}

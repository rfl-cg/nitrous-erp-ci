import { type Schemas } from "@nitrous/api-client";
import { ArrowCounterClockwise, ArrowsClockwise, DownloadSimple, Prohibit, Warning } from "@phosphor-icons/react";
import { useQuery, useQueryClient } from "@tanstack/react-query";
import { useEffect, useState, type FormEvent } from "react";
import { msgErro } from "../../lib/erro";
import { brl, contagem, dataBR, dataHoraBR } from "../../lib/format";
import { inteiro, qtd } from "../../lib/numeros";
import { api } from "../../lib/session";
import { LinhaProduto } from "../../ui/LinhaProduto";
import { Field, Input, Modal, Select, useToast } from "../../ui/ui";
import { useBaixarArquivo } from "../../ui/useBaixarArquivo";
import { ErroOpcoes } from "../../ui/ErroCarregar";
import { desfazimentoAtivo, useDesfazimentos } from "./desfazimentos";
import { Progresso } from "./Progresso";

type Previa = Schemas["DesfazerPrevia"];
type Recurso = Previa["recurso"];
type Execucao = Schemas["DesfazimentoGC"];
type Loja = { id: string; nome: string };

const RECURSOS: { value: Recurso; label: string }[] = [
  { value: "estoque", label: "Estoque" },
  { value: "contas_receber", label: "Contas a receber" },
  { value: "contas_pagar", label: "Contas a pagar" },
];

const STATUS: Record<Execucao["status"], { txt: string; cls: string }> = {
  pendente: { txt: "Na fila", cls: "s-wait" },
  executando: { txt: "Desfazendo", cls: "s-info" },
  concluida: { txt: "Concluída", cls: "s-ok" },
  cancelada: { txt: "Cancelada", cls: "s-draft" },
  interrompida: { txt: "Interrompida", cls: "s-cancel" },
};

/** «Desfazer a importação» (TROCA-78): de um tipo de dado e de uma loja, retira o que continua como foi importado. */
export function DesfazerImportacao({ lojas, migrando }: { /** lojas do Nitrous vinculadas ao GestãoClick */ lojas: Loja[]; migrando: boolean }) {
  const toast = useToast();
  const qc = useQueryClient();
  const { baixar } = useBaixarArquivo();
  const consultaExecucoes = useDesfazimentos();
  const execucoes = Array.isArray(consultaExecucoes.data) ? consultaExecucoes.data : [];
  const atual = execucoes[0];
  const rodando = desfazimentoAtivo(atual);
  const [recurso, setRecurso] = useState<Recurso>("estoque");
  const [lojaEscolhida, setLoja] = useState("");
  const loja = lojas.some((l) => l.id === lojaEscolhida) ? lojaEscolhida : (lojas[0]?.id ?? "");
  const [pedido, setPedido] = useState<{ recurso: Recurso; loja: string }>();
  const [confirmando, setConfirmando] = useState(false);
  const [ocupado, setOcupado] = useState(false);
  const emDia = !!pedido && pedido.recurso === recurso && pedido.loja === loja;
  const previa = useQuery({
    queryKey: ["gc-desfazer-previa", pedido?.recurso, pedido?.loja],
    queryFn: () => api.call(api.client.GET("/migracao-gestaoclick/api/desfazer/previa", { params: { query: { recurso: pedido!.recurso, loja_id: pedido!.loja } } })),
    enabled: !!pedido,
    staleTime: 0,
    retry: false,
    refetchOnWindowFocus: false,
  });
  const p = emDia ? previa.data : undefined;

  // terminada a operação, o estoque, o financeiro, a conferência e a prévia mudaram
  useEffect(() => {
    if (atual && !rodando) for (const k of [["gc-desfazer-previa"], ["gc-conferencias"], ["gc-previa"], ["produtos"], ["financeiro"]]) qc.invalidateQueries({ queryKey: k });
  }, [atual?.status, atual, rodando, qc]);

  const verificar = () => {
    if (emDia) void previa.refetch();
    else setPedido({ recurso, loja });
  };

  const sobre = async (id: string, op: "cancelar" | "retomar") => {
    setOcupado(true);
    try {
      if (op === "cancelar") await api.call(api.client.POST("/migracao-gestaoclick/api/desfazimentos/{id}/cancelar", { params: { path: { id } } }));
      else await api.call(api.client.POST("/migracao-gestaoclick/api/desfazimentos/{id}/retomar", { params: { path: { id } } }));
      await qc.invalidateQueries({ queryKey: ["gc-desfazimentos"] });
    } catch (e) {
      toast(msgErro(e, op === "cancelar" ? "Não foi possível cancelar o desfazimento." : "Não foi possível retomar o desfazimento."), "erro");
    } finally {
      setOcupado(false);
    }
  };

  return (
    <section className="fsec reveal" aria-labelledby="gc-desfazer" data-testid="gc-desfazer">
      <header>
        <h2 id="gc-desfazer">
          <ArrowCounterClockwise className="ic" aria-hidden="true" /> Desfazer a importação
        </h2>
        <p>
          Retira o estoque ou as contas em aberto importados para uma loja, para que sejam importados novamente com os valores atuais do GestãoClick. Somente o que continua como foi importado é
          desfeito. Cadastros, fotos e histórico são mantidos.
        </p>
      </header>
      <div className="fgrid">
        <Field label="Dados importados">
          <Select value={recurso} onChange={(e) => setRecurso(e.target.value as Recurso)} options={RECURSOS} data-testid="gc-desfazer-recurso" />
        </Field>
        <Field label="Loja">
          <Select value={loja} onChange={(e) => setLoja(e.target.value)} options={lojas.map((l) => ({ value: l.id, label: l.nome }))} data-testid="gc-desfazer-loja" />
        </Field>
      </div>
      <div className="gc-acoes">
        <button type="button" className="btn" onClick={verificar} disabled={!loja || rodando || migrando || (emDia && previa.isFetching)} data-testid="gc-desfazer-verificar">
          {emDia && previa.isFetching ? "Verificando…" : "Verificar registros"}
        </button>
      </div>
      {emDia && <ErroOpcoes q={previa} oque="os registros que podem ser desfeitos" />}
      {p && <Resultado previa={p} bloqueado={rodando || migrando} onDesfazer={() => setConfirmando(true)} />}
      {p && confirmando && (
        <Confirmacao
          previa={p}
          onFechar={() => setConfirmando(false)}
          onIniciado={async () => {
            setConfirmando(false);
            setPedido(undefined);
            await qc.invalidateQueries({ queryKey: ["gc-desfazimentos"] });
          }}
        />
      )}
      <ErroOpcoes q={consultaExecucoes} oque="as operações de «Desfazer a importação»" />
      {execucoes.length > 0 && (
        <div className="gc-execucoes">
          {execucoes.slice(0, 5).map((x, i) => (
            <details key={x.id} className="gc-exec" open={i === 0} data-testid="gc-desfazimento">
              <summary>
                <span className={`status ${STATUS[x.status].cls}`}>{x.cancelando ? "Cancelando…" : STATUS[x.status].txt}</span>
                <span>
                  {RECURSOS.find((r) => r.value === x.recursos?.[0])?.label} · {x.loja_nome}
                </span>
                <small className="muted">{dataHoraBR(x.criado_em)}</small>
              </summary>
              <p className="muted gc-quebra">Motivo: {x.motivo}</p>
              {x.mensagem && <p className={x.status === "interrompida" ? "gc-erro" : "muted"}>{x.mensagem}</p>}
              <Progresso
                itens={x.progresso}
                detalhe={(r) => `${contagem(r.criados, "desfeito", "desfeitos")} · ${contagem(r.ignorados, "mantido", "mantidos")}${r.erros ? ` · ${contagem(r.erros, "erro", "erros")}` : ""}`}
              />
              <div className="gc-acoes">
                {desfazimentoAtivo(x) && !x.cancelando && (
                  <button type="button" className="btn" onClick={() => sobre(x.id, "cancelar")} disabled={ocupado}>
                    <Prohibit className="ic" aria-hidden="true" /> Cancelar desfazimento
                  </button>
                )}
                {x.status === "interrompida" && (
                  <button type="button" className="btn primary" onClick={() => sobre(x.id, "retomar")} disabled={ocupado || migrando}>
                    <ArrowsClockwise className="ic" aria-hidden="true" /> Retomar desfazimento
                  </button>
                )}
                {x.qtd_erros > 0 && (
                  <button type="button" className="btn ghost" onClick={() => baixar(`/migracao-gestaoclick/api/execucoes/${x.id}/relatorio`, { falha: "Não foi possível baixar o relatório de erros." })}>
                    <DownloadSimple className="ic" aria-hidden="true" /> Relatório de erros
                  </button>
                )}
              </div>
            </details>
          ))}
        </div>
      )}
    </section>
  );
}

function Resultado({ previa: p, bloqueado, onDesfazer }: { previa: Previa; bloqueado: boolean; onDesfazer: () => void }) {
  const estoque = p.recurso === "estoque";
  return (
    <div className="gc-previa" data-testid="gc-desfazer-previa">
      {p.total === 0 ? (
        <p className="muted" role="status">
          Nenhum registro importado pela API nesta loja para os dados selecionados.
        </p>
      ) : (
        <dl className="gc-faixas gc-desfazer-resumo">
          <div>
            <dt>Registros importados nesta loja</dt>
            <dd data-testid="gc-desfazer-total">{inteiro(p.total)}</dd>
          </div>
          <div>
            <dt>Registros que serão desfeitos</dt>
            <dd data-testid="gc-desfazer-sim">{inteiro(p.desfazer)}</dd>
          </div>
          <div>
            <dt>Registros que serão mantidos</dt>
            <dd data-testid="gc-desfazer-nao">{inteiro(p.nao_desfazer)}</dd>
          </div>
          <div>
            <dt>{estoque ? "Quantidade a estornar" : "Valor a retirar"}</dt>
            <dd>{estoque ? qtd(p.quantidade) : brl(p.valor)}</dd>
          </div>
        </dl>
      )}
      {p.motivos.length > 0 && (
        <div>
          <h3>Motivos dos registros mantidos</h3>
          <ul className="gc-motivos">
            {p.motivos.map((m) => (
              <li key={m.motivo}>
                {m.motivo}: <b>{inteiro(m.quantidade)}</b>
              </li>
            ))}
          </ul>
        </div>
      )}
      {p.bloqueados.length > 0 && (
        <div>
          <h3>{estoque ? "Produtos mantidos, para contagem manual" : "Contas mantidas"}</h3>
          {estoque ? (
            <ul className="lp-lista gc-lista">
              {p.bloqueados.map((b) => (
                <LinhaProduto
                  key={b.id}
                  foto={b.foto_id}
                  nome={b.ref}
                  secundaria={[b.codigo && `Código ${b.codigo}`, b.motivo].filter(Boolean).join(" · ")}
                  colunas={[{ titulo: "Quantidade", valor: qtd(b.quantidade) }]}
                />
              ))}
            </ul>
          ) : (
            <ul className="gc-lista">
              {p.bloqueados.map((b) => (
                <li key={b.id} className="gc-conta">
                  <span className="gc-conta-texto">
                    {b.ref}
                    <small className="muted">
                      {b.vencimento ? `Vencimento ${dataBR(b.vencimento)} · ` : ""}
                      {b.motivo}
                    </small>
                  </span>
                  <span className="gc-conta-valor">{brl(b.valor)}</span>
                </li>
              ))}
            </ul>
          )}
          {p.nao_desfazer > p.bloqueados.length && (
            <p className="muted">
              Exibidos {inteiro(p.bloqueados.length)} de {inteiro(p.nao_desfazer)} registros mantidos.
            </p>
          )}
        </div>
      )}
      {p.desfazer > 0 && (
        <div className="gc-acoes">
          <button type="button" className="btn danger" onClick={onDesfazer} disabled={bloqueado} data-testid="gc-desfazer-abrir">
            Desfazer a importação
          </button>
        </div>
      )}
    </div>
  );
}

function Confirmacao({ previa: p, onFechar, onIniciado }: { previa: Previa; onFechar: () => void; onIniciado: () => void }) {
  const [confirmacao, setConfirmacao] = useState("");
  const [motivo, setMotivo] = useState("");
  const [erro, setErro] = useState("");
  const [enviando, setEnviando] = useState(false);
  const enviar = async (e: FormEvent) => {
    e.preventDefault();
    if (enviando) return;
    setEnviando(true);
    setErro("");
    try {
      await api.call(api.client.POST("/migracao-gestaoclick/api/desfazer", { body: { recurso: p.recurso, loja_id: p.loja_id, confirmacao, motivo } }));
      onIniciado();
    } catch (x) {
      setErro(msgErro(x, "Não foi possível desfazer a importação."));
      setEnviando(false);
    }
  };
  return (
    <Modal
      open
      onClose={onFechar}
      title="Desfazer a importação?"
      footer={
        <>
          <button type="button" className="btn ghost" onClick={onFechar}>
            Cancelar
          </button>
          <button type="submit" form="gc-desfazer-form" className="btn danger" disabled={enviando} data-testid="gc-desfazer-confirmar">
            {enviando ? "Iniciando…" : "Desfazer a importação"}
          </button>
        </>
      }
    >
      <form id="gc-desfazer-form" onSubmit={enviar} className="gc-desfazer-form">
        <p className="gc-aviso">
          <Warning className="ic" aria-hidden="true" />
          <span>
            {p.titulo} da loja {p.loja_nome}: {contagem(p.desfazer, "registro será desfeito", "registros serão desfeitos")} e {contagem(p.nao_desfazer, "será mantido", "serão mantidos")}.
          </span>
        </p>
        <Field label="Nome da loja" hint={`Digite ${p.loja_nome} para confirmar.`}>
          <Input value={confirmacao} onChange={(e) => setConfirmacao(e.target.value)} autoComplete="off" name="confirmacao" maxLength={200} data-testid="gc-desfazer-nome" />
        </Field>
        <Field label="Motivo">
          <Input value={motivo} onChange={(e) => setMotivo(e.target.value)} autoComplete="off" name="motivo" maxLength={300} data-testid="gc-desfazer-motivo" />
        </Field>
        {erro && (
          <p className="gc-erro" role="alert" data-testid="gc-desfazer-erro">
            {erro}
          </p>
        )}
      </form>
    </Modal>
  );
}

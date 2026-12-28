import { ehStatus, msgErro, msgErroCampo } from "../../lib/erro";
import type { Schemas } from "@nitrous/api-client";
import { ArrowsClockwise, Bank, Gear, MagnifyingGlass, UploadSimple, Wallet } from "@phosphor-icons/react";
import { keepPreviousData, useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { useEffect, useState } from "react";
import { useDebouncedValor } from "../../lib/debounce";
import { brl } from "../../lib/format";
import { fmtDiaISO } from "../../lib/datas";
import { api, useCan } from "../../lib/session";
import { TabelaResponsiva } from "../../ui/ListaCartoes";
import { Button, Empty, Field, Modal, Select, Spinner, useConfirm, useToast, ThAcoes } from "../../ui/ui";
import { ErroApoio, ErroCarregar, erroDoDetalhe, ErroOpcoes } from "../../ui/ErroCarregar";
import { OQUE } from "../../lib/nomes-apoio";
import { naMaquininha, useFinContas, useFinPlano } from "../financeiro/comum";
import { CanaisPagina, type Conta, MarcaCanal, Selo, POR_PAGINA, Paginas, useContas } from "./comum";
import { useReiniciarAoTrocar } from "../../lib/useReiniciarAoTrocar";
import { ComMicrofone } from "../../ui/Microfone";
import { SelectBusca } from "../../ui/SelectBusca";

// CV-11: aba «Tarifas e repasses». Um repasse por pedido do canal: o líquido previsto, o que o canal liberou e a diferença. O Mercado Livre
// paga pelo Mercado Pago (relatório de liberações importado aqui, que também entra na Conciliação); a Shopee informa pelo detalhe de pagamento.

type Repasse = Schemas["RepasseCanal"];

const FILTROS = [
  { v: "", t: "Todos" },
  { v: "previsto", t: "A receber" },
  { v: "a_conciliar", t: "A conciliar" },
  { v: "divergente", t: "Divergentes" },
  { v: "conciliado", t: "Conciliados" },
] as const;
type Filtro = (typeof FILTROS)[number]["v"];

const ESTADO: Record<Repasse["estado"], { texto: string; tom: "ok" | "wait" | "cancel" | "draft" | "info" }> = {
  previsto: { texto: "A receber", tom: "draft" },
  recebido: { texto: "Recebido", tom: "info" },
  divergente: { texto: "Divergente", tom: "cancel" },
  conciliado: { texto: "Conciliado", tom: "ok" },
};

const dataRepasse = (d?: string | null) => fmtDiaISO(d, "—");

function Cartao({ titulo, valor, nota, testid, tom }: { titulo: string; valor: string; nota?: string; testid: string; tom?: "neg" }) {
  return (
    <div className="cv-resumo-c" data-testid={testid}>
      <small>{titulo}</small>
      <b className={`num ${tom === "neg" ? "cv-neg" : ""}`}>{valor}</b>
      {nota && <span>{nota}</span>}
    </div>
  );
}

/** Envia a planilha do relatório de liberações (multipart) com a conta bancária escolhida. */
async function enviarRelatorio(conta: string, arquivo: File): Promise<Schemas["RelatorioLiberacoes"]> {
  return api.upload<Schemas["RelatorioLiberacoes"]>("/canais/repasses/liberacoes", arquivo, arquivo.name, "POST", { campos: { conta_bancaria_id: conta } });
}

function ImportarRelatorio({ aberto, onFechar }: { aberto: boolean; onFechar: () => void }) {
  const qc = useQueryClient();
  const toast = useToast();
  const contas = useFinContas();
  const opcoes = (contas.data?.items ?? []).filter((c) => c.ativo);
  const [conta, setConta] = useState("");
  const [arquivo, setArquivo] = useState<File | null>(null);
  const [erro, setErro] = useState("");
  const [resultado, setResultado] = useState<Schemas["RelatorioLiberacoes"] | null>(null);
  const contaId = conta || opcoes[0]?.id || "";
  useEffect(() => {
    if (!aberto) { setArquivo(null); setErro(""); setResultado(null); }
  }, [aberto]);
  const enviar = useMutation({
    mutationFn: () => enviarRelatorio(contaId, arquivo!),
    onSuccess: (r) => {
      setResultado(r);
      setErro("");
      qc.invalidateQueries({ queryKey: ["canais", "repasses"] });
      qc.invalidateQueries({ queryKey: ["fin-extratos"] });
      toast(r.repetido ? "Este arquivo já havia sido importado." : "Relatório importado.");
    },
    onError: (e) => setErro(msgErroCampo(e, ["arquivo", "conta_bancaria_id"], "Não foi possível importar o relatório.")),
  });
  return (
    <Modal
      open={aberto}
      onClose={onFechar}
      title="Importar relatório de liberações do Mercado Pago"
      footer={
        <>
          <button className="btn" onClick={onFechar}>{resultado ? "Fechar" : "Cancelar"}</button>
          {!resultado && <Button className="primary" carregando={enviar.isPending} disabled={!arquivo || !contaId} onClick={() => enviar.mutate()} data-testid="repasses-importar-enviar"><UploadSimple className="ic" />Importar</Button>}
        </>
      }
    >
      <div className="cv-form">
        <ErroApoio consultas={[[contas, OQUE.contas]]} />
        <p className="cv-muted">O Mercado Livre paga pelo Mercado Pago. No Mercado Pago, baixe o relatório «Liberações de dinheiro» (CSV) do período e envie aqui: cada liberação é vinculada ao pedido pelo número do pedido ou do pagamento e entra na Conciliação. Reenviar o mesmo arquivo não duplica nada.</p>
        <div className="fgrid g2">
          <Field label="Conta bancária" req>
            <Select value={contaId} onChange={(e) => setConta(e.target.value)} options={opcoes.map((c) => ({ value: c.id, label: c.nome }))} data-testid="repasses-importar-conta" />
          </Field>
          <Field label="Arquivo (.csv)" req>
            <input type="file" accept=".csv,text/csv,text/plain" onChange={(e) => setArquivo(e.target.files?.[0] ?? null)} data-testid="repasses-importar-arquivo" />
          </Field>
        </div>
        {erro && <p className="cv-erro" role="alert" data-testid="repasses-importar-erro">{erro}</p>}
        {resultado && (
          <div className="cv-callout" role="status" data-testid="repasses-importar-resultado">
            <div>
              <b>{resultado.mensagem}</b>
              <p>{resultado.linhas} liberações lidas · {resultado.casadas} vinculadas a pedidos · {resultado.sem_pedido} sem pedido · {resultado.novas} novas na Conciliação</p>
            </div>
          </div>
        )}
      </div>
    </Modal>
  );
}

function ConfigurarTarifas({ contas, onFechar }: { contas: Conta[]; onFechar: () => void }) {
  const qc = useQueryClient();
  const toast = useToast();
  const podeSalvar = useCan()("canais.configurar");
  const bancos = useFinContas();
  const plano = useFinPlano();
  const [contaId, setContaId] = useState(contas[0]?.id ?? "");
  const cfg = useQuery({ queryKey: ["canais", "config-tarifas", contaId], enabled: !!contaId, queryFn: () => api.call(api.client.GET("/canais/contas/{id}/config-tarifas", { params: { path: { id: contaId } } })) });
  const [planoId, setPlanoId] = useState("");
  const [bancoId, setBancoId] = useState("");
  useEffect(() => {
    if (!cfg.data) return;
    setPlanoId(cfg.data.plano_conta_id ?? "");
    setBancoId(cfg.data.conta_bancaria_id ?? "");
  }, [cfg.data]);
  const despesas = (plano.data ?? []).filter((p) => p.movimentacao === "pagamento" && p.nivel === 3 && p.ativo);
  const salvar = useMutation({
    mutationFn: () => api.call(api.client.PUT("/canais/contas/{id}/config-tarifas", { params: { path: { id: contaId } }, body: { plano_conta_id: planoId || undefined, centro_custo_id: undefined, conta_bancaria_id: bancoId || undefined } })),
    onSuccess: () => { toast("Configuração salva."); qc.invalidateQueries({ queryKey: ["canais", "config-tarifas"] }); onFechar(); },
    onError: (e) => toast(msgErro(e)),
  });
  return (
    <Modal open onClose={onFechar} title="Tarifas e repasses: configuração"
      footer={<><button className="btn" onClick={onFechar}>Cancelar</button>{podeSalvar && !erroDoDetalhe(cfg) && <Button className="primary" carregando={salvar.isPending} onClick={() => salvar.mutate()} data-testid="repasses-config-salvar">Salvar</Button>}</>}>
      <div className="cv-form">
        {contas.length > 1 && (
          <Field label="Conta do canal">
            <Select value={contaId} onChange={(e) => setContaId(e.target.value)} options={contas.map((c) => ({ value: c.id, label: c.apelido }))} />
          </Field>
        )}
        {/* UX-27: a configuração não carregou; sem isto os campos vinham em «Padrão» e «Salvar» gravava por cima da que existe */}
        {cfg.isLoading ? <Spinner /> : erroDoDetalhe(cfg) ? <ErroCarregar q={cfg} oque="a configuração das tarifas" /> : (
          <div className="fgrid g2">
            <Field label="Conta do plano das tarifas" hint="Despesa lançada na baixa do recebimento. Vazio: «Comissões de marketplace», se existir, ou a categoria padrão da DRE.">
              <SelectBusca value={planoId} onChange={(e) => setPlanoId(e.target.value)} placeholder="Padrão" disabled={!podeSalvar} options={despesas.map((p) => ({ value: p.id, label: `${p.codigo} ${p.nome}` }))} data-testid="repasses-config-plano" />
              <ErroOpcoes q={plano} oque="o plano de contas" />
            </Field>
            <Field label="Conta bancária dos repasses" hint="Onde o canal deposita: usada para achar a entrada no extrato.">
              <Select value={bancoId} onChange={(e) => setBancoId(e.target.value)} placeholder="Selecione" disabled={!podeSalvar} options={(bancos.data?.items ?? []).filter((c) => c.ativo).map((c) => ({ value: c.id, label: c.nome }))} data-testid="repasses-config-banco" />
              <ErroOpcoes q={bancos} oque="as contas bancárias" />
            </Field>
          </div>
        )}
      </div>
    </Modal>
  );
}

export function RepassesCanais() {
  const can = useCan();
  const toast = useToast();
  const qc = useQueryClient();
  const contas = useContas(can("canais.ver"));
  const [filtro, setFiltro] = useState<Filtro>("");
  const [texto, setTexto] = useState("");
  const [conta, setConta] = useState("");
  const [pagina, setPagina] = useState(1);
  const [importar, setImportar] = useState(false);
  const [config, setConfig] = useState(false);
  const q = useDebouncedValor(texto.trim(), 300);
  const lista = useQuery({
    queryKey: ["canais", "repasses", filtro, q, conta, pagina],
    enabled: can("canais.repasses.ver"),
    queryFn: () => api.call(api.client.GET("/canais/repasses", { params: { query: { estado: filtro || undefined, busca: q || undefined, conta_id: conta || undefined, page: pagina, per_page: POR_PAGINA } } })),
    placeholderData: keepPreviousData,
    refetchInterval: 30_000,
  });
  const resumo = useQuery({
    queryKey: ["canais", "repasses", "resumo", conta],
    enabled: can("canais.repasses.ver"),
    queryFn: () => api.call(api.client.GET("/canais/repasses/resumo", { params: { query: { conta_id: conta || undefined } } })),
    placeholderData: keepPreviousData,
  });
  useReiniciarAoTrocar([filtro, q, conta], () => { setPagina(1); });
  const itens = lista.data?.items ?? [];
  const total = lista.data?.total ?? 0;
  const r = resumo.data;
  // 422 em «confirmar_diferenca»: a diferença que vira tarifa não é a esperada; a pessoa confirma o valor antes de lançar
  const [confirmar, setConfirmar] = useState<{ id: string; msg: string } | null>(null);
  const { confirm, node: avisoMaquininha } = useConfirm();
  const conciliar = useMutation({
    mutationFn: (v: { id: string; confirmar?: boolean }) =>
      naMaquininha(confirm, (maquininha) =>
        api.call(api.client.POST("/canais/repasses/{id}/conciliar", { params: { path: { id: v.id } }, body: { confirmar_diferenca: v.confirmar || undefined, confirmar_cobranca_na_maquininha: maquininha || undefined } })),
      ),
    onSuccess: (feito) => { setConfirmar(null); if (!feito) return; toast("Repasse conciliado: a baixa e a tarifa foram lançadas."); qc.invalidateQueries({ queryKey: ["canais", "repasses"] }); },
    onError: (e, v) => {
      const msg = ehStatus(e, 422) ? e.fields.confirmar_diferenca : undefined;
      if (msg && !v.confirmar) setConfirmar({ id: v.id, msg });
      else { setConfirmar(null); toast(msgErro(e)); }
    },
  });
  const shopee = (contas.data ?? []).filter((c) => c.canal === "shopee" && c.situacao === "conectada");
  const atualizar = useMutation({
    mutationFn: () => Promise.all(shopee.filter((c) => !conta || c.id === conta).map((c) => api.call(api.client.POST("/canais/repasses/atualizar", { body: { conta_id: c.id } })))),
    onSuccess: () => { toast("Repasses da Shopee consultados."); qc.invalidateQueries({ queryKey: ["canais", "repasses"] }); },
    onError: (e) => toast(msgErro(e)),
  });
  const podeConciliar = can("canais.repasses.conciliar");
  const acoes = (
    <>
      {podeConciliar && <button className="btn" onClick={() => setImportar(true)} data-testid="repasses-importar"><UploadSimple className="ic" />Importar relatório do Mercado Pago</button>}
      {podeConciliar && shopee.length > 0 && <Button carregando={atualizar.isPending} onClick={() => atualizar.mutate()} data-testid="repasses-atualizar"><ArrowsClockwise className="ic" />Buscar repasses da Shopee</Button>}
      {can("canais.ver") && (contas.data?.length ?? 0) > 0 && <button className="btn" onClick={() => setConfig(true)} data-testid="repasses-config"><Gear className="ic" />Configurar</button>}
    </>
  );
  return (
    <CanaisPagina titulo="Tarifas e repasses" perm="canais.repasses.ver" acoes={acoes}>
      <ErroApoio consultas={[[contas, OQUE.contasCanais]]} />
      {/* UX-27: sem isto os cartões mostravam R$ 0,00 e «0 divergentes», como se não houvesse nada a receber */}
      <ErroOpcoes q={resumo} oque="o resumo das tarifas e repasses" />
      <div className="cv-resumo" aria-live="polite">
        <Cartao testid="resumo-tarifas" titulo="Tarifas dos pedidos" valor={brl(r?.tarifas)} nota={r ? `Comissão ${brl(r.comissao)} · Fixa ${brl(r.tarifa_fixa)} · Frete ${brl(r.frete_vendedor)}` : undefined} />
        <Cartao testid="resumo-previsto" titulo="A receber do canal" valor={brl(r?.valor_previsto)} nota={r ? `${r.previstos} ${r.previstos === 1 ? "pedido" : "pedidos"}` : undefined} />
        <Cartao testid="resumo-a-conciliar" titulo="A conciliar" valor={brl(r?.valor_a_conciliar)} nota={r ? `${r.a_conciliar} ${r.a_conciliar === 1 ? "repasse" : "repasses"}` : undefined} />
        <Cartao testid="resumo-divergentes" titulo="Divergentes" valor={String(r?.divergentes ?? 0)} nota={r ? `Diferença ${brl(r.diferenca_total)}` : undefined} tom={r && r.divergentes > 0 ? "neg" : undefined} />
      </div>
      <div className="cv-barra">
        <div className="seg cv-seg" role="group" aria-label="Filtro dos repasses">
          {FILTROS.map((f) => <button key={f.v} aria-pressed={filtro === f.v} onClick={() => setFiltro(f.v)} data-testid={`repasses-filtro-${f.v || "todos"}`}>{f.t}</button>)}
        </div>
      </div>
      <div className="cv-barra">
        <label className="cv-busca"><MagnifyingGlass className="ic" aria-hidden /><ComMicrofone aoTexto={setTexto}><input value={texto} onChange={(e) => setTexto(e.target.value)} placeholder="Nº do pedido, do pacote ou comprador" aria-label="Buscar repasses" data-testid="repasses-busca" /></ComMicrofone></label>
        {(contas.data?.length ?? 0) > 1 && <Select value={conta} onChange={(e) => setConta(e.target.value)} placeholder="Todas as contas" options={(contas.data ?? []).map((c) => ({ value: c.id, label: c.apelido }))} aria-label="Conta" />}
      </div>
      {lista.isLoading ? <Spinner /> : lista.isError ? <Empty title="Não foi possível carregar os repasses" text="Tente novamente em instantes." /> : itens.length === 0 ? (
        <Empty icon={<Wallet />} title={filtro || q ? "Nenhum repasse com esse filtro" : "Nenhum repasse ainda"} text={filtro || q ? "Altere o filtro ou a busca." : "Cada pedido pago dos canais gera um repasse previsto. No Mercado Livre, importe o relatório de liberações do Mercado Pago para ver o que foi liberado."} />
      ) : (
        <>
          <TabelaResponsiva rotulo="Tarifas e repasses"
            className="table-wrap"
            reiniciar={`${filtro}${q}${conta}${pagina}`}
            colunas={[
              { id: "pedido", label: "Pedido no canal", prioridade: 1 },
              { id: "venda", label: "Venda", prioridade: 2 },
              { id: "bruto", label: "Cobrado", prioridade: 2 },
              { id: "tarifas", label: "Tarifas", prioridade: 1 },
              { id: "esperado", label: "Líquido previsto", prioridade: 1 },
              { id: "liberado", label: "Liberado", prioridade: 1 },
              { id: "dif", label: "Diferença", prioridade: 2 },
              { id: "estado", label: "Estado", prioridade: 1 },
              { id: "acoes", label: "Ações", prioridade: 1, papel: "acoes" },
            ]}
          >
            <table data-testid="repasses-lista">
              <thead>
                <tr><th>Pedido no canal</th><th>Venda</th><th className="r">Cobrado</th><th className="r">Tarifas</th><th className="r">Líquido previsto</th><th className="r">Liberado</th><th className="r">Diferença</th><th>Estado</th><ThAcoes /></tr>
              </thead>
              <tbody>
                {itens.map((p: Repasse) => {
                  const e = ESTADO[p.estado];
                  const dif = Number(p.diferenca);
                  return (
                    <tr key={p.id} data-testid="repasse-linha" data-ext={p.ext_pedido_id} data-estado={p.estado}>
                      <td><div className="cv-cel"><MarcaCanal canal={p.canal} pequena /><div><span className="mono">{p.ext_pedido_id}</span><small>{p.conta_apelido}</small></div></div></td>
                      <td>{p.numero_venda !== null ? <span className="num">nº {p.numero_venda}</span> : <span className="muted">—</span>}</td>
                      <td className="r num">{brl(p.bruto)}</td>
                      <td className="r num">{brl(p.tarifas)}<small className="cv-sub">{p.tarifas_fonte === "pagamento" ? "do pagamento" : "do pedido"}</small></td>
                      <td className="r num">{brl(p.esperado)}</td>
                      <td className="r num">{p.recebido !== null ? <>{brl(p.recebido)}<small className="cv-sub">{dataRepasse(p.liberado_em)}</small></> : <span className="muted">—</span>}</td>
                      <td className={`r num ${dif !== 0 && p.recebido !== null ? "cv-neg" : ""}`}>{p.recebido !== null ? brl(p.diferenca) : "—"}</td>
                      <td><Selo tom={e.tom}>{e.texto}</Selo></td>
                      <td className="cv-ac">
                        {podeConciliar && p.conciliavel && <Button className="sm primary" carregando={conciliar.isPending && conciliar.variables?.id === p.id} onClick={() => conciliar.mutate({ id: p.id })} data-testid="repasse-conciliar"><Bank className="ic" />Conciliar</Button>}
                      </td>
                    </tr>
                  );
                })}
              </tbody>
            </table>
          </TabelaResponsiva>
          <Paginas pagina={pagina} total={total} aoMudar={setPagina} />
        </>
      )}
      <ImportarRelatorio aberto={importar} onFechar={() => setImportar(false)} />
      {avisoMaquininha}
      <Modal open={!!confirmar} onClose={() => setConfirmar(null)} title="Confirmar a diferença como tarifa"
        footer={<><button className="btn" onClick={() => setConfirmar(null)} data-testid="repasse-diferenca-cancelar">Cancelar</button><Button className="primary" carregando={conciliar.isPending} onClick={() => confirmar && conciliar.mutate({ id: confirmar.id, confirmar: true })} data-testid="repasse-diferenca-confirmar">Confirmar e lançar a tarifa</Button></>}>
        <p data-testid="repasse-diferenca-msg">{confirmar?.msg}</p>
      </Modal>
      {config && <ConfigurarTarifas contas={contas.data ?? []} onFechar={() => setConfig(false)} />}
    </CanaisPagina>
  );
}

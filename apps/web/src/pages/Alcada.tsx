import { msgErro } from "../lib/erro";
import { acaoConflitoDeEdicao } from "../lib/versao-edicao";
import "./fechamento.css";
import "./alcada-fluxo.css";
import { ApiError } from "@nitrous/api-client";
import { useQuery, useQueryClient } from "@tanstack/react-query";
import { useState } from "react";
import { brl } from "../lib/format";
import { api, useCan } from "../lib/session";
import { Field, Input, Select, Spinner, Switch, useConfirm, useToast } from "../ui/ui";
import { AvisoAtualizar, ErroApoio, ErroCarregar, estadoDaLista } from "../ui/ErroCarregar";
import { Head } from "./Configuracoes";
import { useLojas } from "../lib/listas-apoio";
import { OQUE } from "../lib/nomes-apoio";
import { virgula } from "../lib/numeros";
import { type Fluxo, FluxoEditor, OpcoesAprovacao, Substitutos } from "./AlcadaFluxo";
import { usePerguntaNoCelular } from "./secoesNoCelular";

// OE-19 e ALC-02: alçada de compra, de pagamento e de venda. Pequena tela de configuração; a caixa de pedidos para aprovar é a P-01b.

const tipos = [
  { value: "compra", label: "Compra", texto: "A compra lança estoque e financeiro somente após a aprovação." },
  { value: "pagamento", label: "Pagamento", texto: "A conta a pagar é baixada somente após a aprovação." },
  { value: "venda", label: "Venda", texto: "A venda é concretizada (gerar venda ou situação que lança estoque e financeiro) somente após a aprovação. Preencha o valor total, o desconto médio ou os dois." },
];

export function Alcada() {
  const toast = useToast();
  const qc = useQueryClient();
  const can = useCan();
  const { confirm, node } = useConfirm();
  const podeEditar = can("config.alcada");
  const lojas = useLojas();
  const pergunta = usePerguntaNoCelular();
  const [f, setF] = useState({ tipo: "compra", loja_id: "", limite: "", limite_desconto: "", ativo: true });
  const consulta = useQuery({ refetchOnWindowFocus: !f.limite && !f.limite_desconto && f.ativo, queryKey: ["alcada"], queryFn: () => api.call(api.client.GET("/config/alcada")) });
  const { data, isPending } = consulta;
  const [erro, setErro] = useState("");
  const [editandoFluxo, setEditandoFluxo] = useState<string | null>(null);

  async function rodar(fn: () => Promise<unknown>, ok: string) {
    setErro("");
    try {
      await fn();
      await qc.invalidateQueries({ queryKey: ["alcada"] });
      await qc.invalidateQueries({ queryKey: ["aprovacao"] });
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
  // salvar o valor ou ligar/desligar não pode apagar o fluxo que a regra já tem
  const fluxoDaRegra = (tipo: string, loja?: string | null) => (data?.find((r) => r.tipo === tipo && (r.loja_id ?? "") === (loja ?? ""))?.fluxo as Fluxo | null | undefined) ?? undefined;
  const versaoDaRegra = (tipo: string, loja?: string | null) =>
    data?.find((r) => r.tipo === tipo && (r.loja_id ?? "") === (loja ?? ""))?.atualizado_em ?? "0001-01-01T00:00:00Z";
  const ondeVale = (loja?: string | null, nome?: string | null) => (loja ? `na loja ${nome ?? (lojas.data ?? []).find((l) => l.id === loja)?.nome ?? ""}` : "em toda a empresa");
  const salvar = async () => {
    const rotulo = tipos.find((t) => t.value === f.tipo)?.label.toLowerCase();
    if (!(await pergunta.perguntar("Salvar a alçada?", `A aprovação de ${rotulo} ${ondeVale(f.loja_id)} passa a seguir este limite para todos que lançam esses documentos.`, "Salvar alçada"))) return;
    await rodar(async () => {
      await api.call(api.client.PUT("/config/alcada", { body: { versao: versaoDaRegra(f.tipo, f.loja_id), tipo: f.tipo as "compra", loja_id: f.loja_id || undefined, limite: f.limite, limite_desconto: f.tipo === "venda" ? f.limite_desconto : undefined, ativo: f.ativo, fluxo: fluxoDaRegra(f.tipo, f.loja_id) } }));
      setF({ ...f, limite: "", limite_desconto: "" });
    }, "Alçada salva.");
  };
  const alternar = async (tipo: string, loja_id: string | null, limite: string, limite_desconto: string, ativo: boolean) => {
    const rotulo = tipos.find((t) => t.value === tipo)?.label.toLowerCase();
    if (!(await pergunta.perguntar(ativo ? "Ativar a alçada?" : "Desativar a alçada?", `A aprovação de ${rotulo} ${ondeVale(loja_id)} ${ativo ? "passa a ser exigida" : "deixa de ser exigida"} a todos que lançam esses documentos.`, ativo ? "Ativar alçada" : "Desativar alçada"))) return;
    await rodar(() => api.call(api.client.PUT("/config/alcada", { body: { versao: versaoDaRegra(tipo, loja_id), tipo: tipo as "compra", loja_id: loja_id ?? undefined, limite, limite_desconto: limite_desconto || undefined, ativo, fluxo: fluxoDaRegra(tipo, loja_id) } })), ativo ? "Alçada ativada." : "Alçada desativada.");
  };
  const salvarFluxo = async (r: NonNullable<typeof data>[number], fluxo: Fluxo | null) => {
    const rotulo = tipos.find((t) => t.value === r.tipo)?.label.toLowerCase();
    if (!(await pergunta.perguntar("Alterar quem aprova?", `Muda quem aprova ${rotulo} ${ondeVale(r.loja_id, r.loja_nome)} e os prazos do pedido.`, "Alterar fluxo"))) return false; // o editor continua aberto
    await rodar(() => api.call(api.client.PUT("/config/alcada", { body: { versao: r.atualizado_em, tipo: r.tipo as "compra", loja_id: r.loja_id ?? undefined, limite: r.limite, limite_desconto: r.limite_desconto || undefined, ativo: r.ativo, fluxo: fluxo ?? undefined } })), fluxo ? "Fluxo salvo." : "Fluxo simples.");
  };
  const remover = async (id: string) => {
    if (!(await confirm("Remover a regra?", "Sem regra, o valor deixa de exigir aprovação.", "Remover", true))) return;
    await rodar(() => api.call(api.client.DELETE("/config/alcada/{id}", { params: { path: { id } } })), "Regra removida.");
  };

  return (
    <div className="fechamento" data-testid="alcada">
      <Head titulo="Alçada de compra, pagamento e venda" />
      <p className="muted fech-intro">
        Defina o valor a partir do qual uma compra, um pagamento ou uma venda (e, na venda, o desconto médio) exige a aprovação de quem tem essa permissão. Sem regra, ou com a regra desativada, nada é alterado. A regra da loja prevalece sobre a da empresa. Quem solicita não aprova o próprio pedido. O limite aplica-se por documento: as parcelas de um mesmo parcelamento são somadas, e a baixa considera o valor efetivamente pago (com juros, multa e tarifa).
      </p>
      {erro && <div className="fech-erro" role="alert">{erro}</div>}
      {isPending && <Spinner />}
      <AvisoAtualizar q={consulta} />
      {estadoDaLista(consulta, false) === "erro" && <ErroCarregar q={consulta} oque="a alçada" />}
      <ErroApoio consultas={[[lojas, OQUE.lojas]]} />
      {data && (
        <>
          {podeEditar && (
            <section className="fech-card reveal" aria-label="Nova regra">
              <div>
                <b>Definir alçada</b>
                <small>{tipos.find((t) => t.value === f.tipo)?.texto} A regra aplica-se a partir deste valor (inclusive).</small>
              </div>
              <div className="fech-acoes">
                <Field label="Tipo">
                  <Select value={f.tipo} onChange={(e) => setF({ ...f, tipo: e.target.value })} options={tipos.map((t) => ({ value: t.value, label: t.label }))} aria-label="Tipo" />
                </Field>
                <Field label="Abrangência">
                  <Select value={f.loja_id} onChange={(e) => setF({ ...f, loja_id: e.target.value })} options={[{ value: "", label: "Empresa toda" }, ...(lojas.data ?? []).map((l) => ({ value: l.id, label: l.nome }))]} aria-label="Abrangência" />
                </Field>
                <Field label={f.tipo === "venda" ? "Valor total (R$)" : "Valor (R$)"} className="fech-min">
                  <Input inputMode="decimal" value={f.limite} placeholder="5.000,00" onChange={(e) => setF({ ...f, limite: e.target.value })} aria-label="Valor da alçada" />
                </Field>
                {f.tipo === "venda" && (
                  <Field label="Desconto médio (%)" className="fech-min">
                    <Input inputMode="decimal" value={f.limite_desconto} placeholder="15" onChange={(e) => setF({ ...f, limite_desconto: e.target.value })} aria-label="Desconto médio da alçada" data-testid="alcada-desconto" />
                  </Field>
                )}
                <button className="btn primary" onClick={salvar} disabled={!f.limite.trim() && !(f.tipo === "venda" && f.limite_desconto.trim())} data-testid="salvar-alcada">
                  Salvar
                </button>
              </div>
            </section>
          )}
          {data.length === 0 ? (
            <p className="muted" data-testid="alcada-vazia">
              Nenhuma regra: compras, pagamentos e vendas não exigem aprovação.
            </p>
          ) : (
            <ul className="fech-lista">
              {data.map((r) => (
                <li key={r.id} className="fech-exc fluxo-item" data-testid="alcada-regra">
                  <div>
                    <b>
                      {tipos.find((t) => t.value === r.tipo)?.label} · {r.loja_nome || "Empresa toda"}
                    </b>
                    <small>
                      {r.limite && `A partir de ${brl(r.limite)}`}
                      {r.limite && r.limite_desconto && " ou "}
                      {r.limite_desconto && `${r.limite ? "desconto" : "A partir de desconto"} médio de ${virgula(r.limite_desconto)}%`} · {r.ativo ? "ligada" : "desligada"} · por {r.por_nome || "—"}
                    </small>
                  </div>
                  {podeEditar && (
                    <div className="fech-acoes">
                      <button className="btn" onClick={() => setEditandoFluxo(editandoFluxo === r.id ? null : r.id)} aria-expanded={editandoFluxo === r.id} data-testid="alcada-fluxo-abrir">
                        {r.fluxo ? "Fluxo" : "Níveis e prazos"}
                      </button>
                      <Switch checked={r.ativo} onChange={(v) => alternar(r.tipo, r.loja_id, r.limite, r.limite_desconto, v)} label={`Alçada de ${r.tipo} ${r.loja_nome || "da empresa"}`} />
                      <button className="btn ghost" onClick={() => remover(r.id)}>
                        Remover
                      </button>
                    </div>
                  )}
                  {editandoFluxo === r.id && (
                    <div className="fluxo-linha">
                      <FluxoEditor inicial={(r.fluxo as Fluxo | null) ?? null} aoSalvar={(fl) => salvarFluxo(r, fl)} aoFechar={() => setEditandoFluxo(null)} />
                    </div>
                  )}
                </li>
              ))}
            </ul>
          )}
          <Substitutos podeEditar={podeEditar || can("alcada.aprovar")} />
          {podeEditar && <OpcoesAprovacao />}
        </>
      )}
      {node}
      {pergunta.node}
    </div>
  );
}

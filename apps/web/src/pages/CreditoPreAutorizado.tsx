import "./fechamento.css";
import { useQuery, useQueryClient } from "@tanstack/react-query";
import { useState } from "react";
import { ApiError } from "@nitrous/api-client";
import { errosDeCampos, msgErro } from "../lib/erro";
import { brl, dataBR } from "../lib/format";
import { cabecalhoIdempotencia, useIntencao } from "../lib/idempotencia";
import { hojeISO } from "../lib/datas";
import { buscarClientesCadastro, useLojas, RECENTES_CLIENTE } from "../lib/listas-apoio";
import { OQUE } from "../lib/nomes-apoio";
import { apiNum } from "../lib/numeros";
import { api, useCan } from "../lib/session";
import { BuscaCampo } from "../ui/BuscaCampo";
import { CampoEscolhido } from "../ui/CampoEscolhido";
import { AvisoAtualizar, ErroApoio, ErroCarregar, estadoDaLista } from "../ui/ErroCarregar";
import { Paginacao } from "../ui/Paginacao";
import { Field, Input, Select, Spinner, Switch, Tabs, useConfirm, useToast } from "../ui/ui";
import { useAcaoUnica } from "../ui/useAcaoUnica";
import { Head } from "./Configuracoes";
import { PessoaSugerida } from "../ui/Sugestao";
import { SelectBusca } from "../ui/SelectBusca";
import { usePerguntaNoCelular } from "./secoesNoCelular";

// PERM-16b: crédito pré-autorizado. Quem aprova libera, antes de o vendedor sair, «até R$ X de desconto acima do limite, até tal data».

const POR_PAGINA = 30;
const SITUACAO: Record<string, string> = { ativo: "disponível", usado: "usado todo", vencido: "vencido", revogado: "revogado", suspenso: "suspenso" };
const vazio = { funcionario_id: "", valor: "", validade: "", loja_id: "", motivo: "" };

export function CreditoPreAutorizado() {
  const toast = useToast();
  const qc = useQueryClient();
  const can = useCan();
  const intencao = useIntencao();
  const { confirm, node } = useConfirm();
  const lojas = useLojas();
  const pergunta = usePerguntaNoCelular();
  const [f, setF] = useState(vazio);
  const [cliente, setCliente] = useState<{ id: string; nome: string } | null>(null);
  const [filtro, setFiltro] = useState<"ativos" | "todos">("ativos");
  const [pagina, setPagina] = useState(1);
  const [erro, setErro] = useState("");
  const [erros, setErros] = useState<Record<string, string>>({});
  const config = useQuery({ queryKey: ["credito-config"], queryFn: () => api.call(api.client.GET("/creditos-preautorizados/config")) });
  const lista = useQuery({
    queryKey: ["creditos", filtro, pagina],
    queryFn: () => api.call(api.client.GET("/creditos-preautorizados", { params: { query: { situacao: filtro, page: pagina, per_page: POR_PAGINA } } })),
  });
  const podeRevogar = can("alcada.aprovar|config.grupos");
  const podeConceder = can("alcada.aprovar") && !!config.data?.ligado && !!config.data.modulo_ativo;
  const hoje = hojeISO();

  const falhou = (e: unknown) => {
    setErros(e instanceof ApiError ? errosDeCampos(e) : {});
    setErro(msgErro(e, "Não foi possível concluir."));
  };
  const atualizar = async () => {
    await qc.invalidateQueries({ queryKey: ["credito-config"] });
    await qc.invalidateQueries({ queryKey: ["creditos"] });
  };
  const ligar = useAcaoUnica(async (ligado: boolean) => {
    if (!(await pergunta.perguntar(ligado ? "Ativar o crédito pré-autorizado?" : "Desativar o crédito pré-autorizado?", `${ligado ? "Passa a valer" : "Deixa de valer"} para todos os vendedores da empresa.`, ligado ? "Ativar crédito" : "Desativar crédito"))) return;
    setErro("");
    try {
      await api.call(api.client.PUT("/creditos-preautorizados/config", { body: { ligado } }));
      await atualizar();
      toast(ligado ? "Crédito pré-autorizado ativado." : "Crédito pré-autorizado desativado.");
    } catch (e) {
      falhou(e);
    }
  });
  const conceder = useAcaoUnica(async () => {
    const vendedor = (config.data?.vendedores ?? []).find((v) => v.id === f.funcionario_id)?.nome ?? "O vendedor";
    if (!(await pergunta.perguntar("Liberar crédito ao vendedor?", `${vendedor} poderá conceder até ${brl(apiNum(f.valor))} de desconto acima do limite, até ${dataBR(f.validade || hoje)}.`, "Liberar crédito"))) return;
    setErro("");
    setErros({});
    const body = { funcionario_id: f.funcionario_id, valor: apiNum(f.valor), validade: f.validade || hoje, loja_id: f.loja_id || undefined, cliente_id: cliente?.id, motivo: f.motivo.trim() || undefined };
    try {
      const c = await intencao(body, (chave) => api.call(api.client.POST("/creditos-preautorizados", { params: { header: cabecalhoIdempotencia(chave) }, body })));
      setF(vazio);
      setCliente(null);
      await atualizar();
      toast(`${c.vendedor} recebeu ${brl(c.valor)} de crédito até ${dataBR(c.validade)}.`);
    } catch (e) {
      falhou(e);
    }
  });
  const revogar = useAcaoUnica(async (id: string, vendedor: string) => {
    if (!(await confirm("Revogar o crédito?", `${vendedor} deixa de poder usar o saldo ainda não utilizado. Vendas já concluídas não são alteradas.`, "Revogar", true))) return;
    setErro("");
    try {
      await api.call(api.client.POST("/creditos-preautorizados/{id}/revogar", { params: { path: { id } } }));
      await atualizar();
      toast("Crédito revogado.");
    } catch (e) {
      falhou(e);
    }
  });

  return (
    <div className="fechamento" data-testid="credito-pre">
      <Head titulo="Crédito pré-autorizado" />
      <p className="muted fech-intro">
        Quem aprova libera, antes da visita, um valor em reais de desconto acima do limite dele, até uma data, para um cliente ou uma loja se quiser. O vendedor consulta o saldo (inclusive sem conexão) e o servidor confere quando o pedido é recebido. Cobre apenas desconto: preço mínimo, parcelas, prazo e crédito do cliente continuam exigindo aprovação.
      </p>
      {erro && <div className="fech-erro" role="alert">{erro}</div>}
      <AvisoAtualizar q={config} />
      {estadoDaLista(config, false) === "erro" && <ErroCarregar q={config} oque="o crédito pré-autorizado" />}
      <ErroApoio consultas={[[lojas, OQUE.lojas]]} />
      {config.data && (
        <section className="fech-card reveal" aria-label="Situação do recurso">
          <div>
            <b>{config.data.ligado ? "Ativado nesta empresa" : "Desativado nesta empresa"}</b>
            <small>
              {!config.data.modulo_ativo
                ? "Válido apenas com os limites de vendas em vigor (modo «Ativo» em Grupos de acesso)."
                : config.data.ligado
                  ? "Ao desativar, os créditos já concedidos deixam de ser aceitos, sem excluir o histórico."
                  : "Com ele desativado, o funcionamento não é alterado."}
            </small>
          </div>
          {can("config.grupos") && (
            <div className="fech-acoes">
              <Switch checked={config.data.ligado} onChange={(v) => void ligar.executar(v)} label="Usar o crédito pré-autorizado" disabled={ligar.ocupado} />
            </div>
          )}
        </section>
      )}
      {podeConceder && (
        <section className="fech-card reveal" aria-label="Novo crédito">
          <div>
            <b>Liberar crédito</b>
            <small>O total em aberto concedido à pessoa não excede o que você pode aprovar. Quem não tem valor máximo de aprovação não tem teto neste caso, como nas aprovações.</small>
          </div>
          <div className="fech-acoes">
            <Field label="Vendedor" req error={erros.funcionario_id}>
              <SelectBusca value={f.funcionario_id} onChange={(e) => setF({ ...f, funcionario_id: e.target.value })} placeholder="Selecione" options={(config.data?.vendedores ?? []).map((v) => ({ value: v.id, label: v.nome }))} aria-label="Vendedor" />
            </Field>
            <Field label="Valor máximo (R$)" req error={erros.valor} className="fech-min">
              <Input inputMode="decimal" value={f.valor} placeholder="300,00" onChange={(e) => setF({ ...f, valor: e.target.value })} aria-label="Valor do crédito" />
            </Field>
            <Field label="Válido até" error={erros.validade} className="fech-data">
              <Input type="date" value={f.validade || hoje} min={hoje} onChange={(e) => setF({ ...f, validade: e.target.value })} aria-label="Válido até" />
            </Field>
            {(lojas.data?.length ?? 0) > 1 && (
              <Field label="Loja" error={erros.loja_id}>
                <Select value={f.loja_id} onChange={(e) => setF({ ...f, loja_id: e.target.value })} options={[{ value: "", label: "Qualquer loja" }, ...(lojas.data ?? []).map((l) => ({ value: l.id, label: l.nome }))]} aria-label="Loja" />
              </Field>
            )}
            {can("cadastros.clientes.ver") && (
              <Field como="div" label="Somente para um cliente" error={erros.cliente_id} className="fech-motivo">
                {cliente ? (
                  <CampoEscolhido nome={cliente.nome} campo="Somente para um cliente" rotulo="Remover o cliente" onLimpar={() => setCliente(null)} />
                ) : (
                  <BuscaCampo label="Somente para um cliente" placeholder="Qualquer cliente" buscar={buscarClientesCadastro} recentes={RECENTES_CLIENTE} render={(p, q) => <PessoaSugerida nome={p.nome} documento={p.documento_formatado} q={q} />} onPick={(p) => setCliente({ id: p.id, nome: p.nome })} />
                )}
              </Field>
            )}
            <Field label="Motivo" error={erros.motivo} className="fech-motivo">
              <Input value={f.motivo} maxLength={300} placeholder="Ex.: viagem da semana" onChange={(e) => setF({ ...f, motivo: e.target.value })} aria-label="Motivo" />
            </Field>
            <button className="btn primary" onClick={() => void conceder.executar()} disabled={conceder.ocupado || !f.funcionario_id || !f.valor.trim()} aria-busy={conceder.ocupado} data-testid="credito-conceder">
              Liberar
            </button>
          </div>
        </section>
      )}
      <Tabs items={[{ value: "ativos", label: "Em vigor" }, { value: "todos", label: "Todos" }]} value={filtro} onChange={(v) => { setFiltro(v); setPagina(1); }} />
      {lista.isPending && <Spinner />}
      <AvisoAtualizar q={lista} />
      {estadoDaLista(lista, false) === "erro" && <ErroCarregar q={lista} oque="os créditos" />}
      {lista.data && lista.data.items.length === 0 && (
        <p className="muted" data-testid="credito-vazio">
          {filtro === "ativos" ? "Nenhum crédito em vigor." : "Nenhum crédito concedido até agora."}
        </p>
      )}
      {!!lista.data?.items.length && (
        <ul className="fech-lista">
          {lista.data.items.map((c) => (
            <li key={c.id} className="fech-exc" data-testid="credito-item">
              <div>
                <b>
                  {c.vendedor} · {brl(c.disponivel)} de {brl(c.valor)}
                </b>
                <small>
                  {SITUACAO[c.situacao]} · até {dataBR(c.validade)}
                  {c.cliente && ` · só ${c.cliente}`}
                  {c.loja && ` · ${c.loja}`} · por {c.concedido_por || "—"}
                  {c.revogado_por && ` · revogado por ${c.revogado_por}`}
                  {c.motivo && ` · ${c.motivo}`}
                </small>
                {c.impedimento && <small className="fech-impedido">{c.impedimento}</small>}
              </div>
              {podeRevogar && !c.revogado_em && c.validade >= hoje && (
                <div className="fech-acoes">
                  <button className="btn ghost" onClick={() => void revogar.executar(c.id, c.vendedor)} disabled={revogar.ocupado}>
                    Revogar
                  </button>
                </div>
              )}
            </li>
          ))}
        </ul>
      )}
      <Paginacao pagina={pagina} total={lista.data?.total ?? 0} tamanho={POR_PAGINA} paginar={setPagina} />
      {node}
      {pergunta.node}
    </div>
  );
}

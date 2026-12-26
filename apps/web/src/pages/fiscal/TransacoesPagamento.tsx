import { msgErro, msgErroSimples, temErrosDeCampo } from "../../lib/erro";
import { CarregarMais, TabelaResponsiva } from "../../ui/ListaCartoes";
import { ApiError, type Schemas } from "@nitrous/api-client";
import { Bank, Plus, Trash } from "@phosphor-icons/react";
import { useQuery, useQueryClient } from "@tanstack/react-query";
import { useState } from "react";
import { brl, dataBR, formatDoc, maskCNPJ } from "../../lib/format";
import { api, useCan, useMe } from "../../lib/session";
import { useListaPaginada } from "../../lib/useListaPaginada";
import { decimalApi } from "../../lib/numeros";
import { Empty, Field, Input, Modal, Motivo, Select, useConfirm, useToast, ThAcoes } from "../../ui/ui";
import { useAcaoUnica } from "../../ui/useAcaoUnica";
import { CorpoDaLista } from "../../ui/CorpoDaLista";
import { AvisoAtualizar, ErroCarregar, estadoDaLista } from "../../ui/ErroCarregar";
import { Selo } from "./comum";
import { RAIZ_CAMADA, useIrParaErro } from "../../lib/ir-para-erro";
import { CampoBusca, MAX_SUGESTOES } from "../../ui/CampoBusca";

type Transacao = Schemas["TransacaoPagamento"];
type Edicao = { id_transacao: string; meio: string; cnpj_receb: string; cnpj_base_psp: string; valor: string; observacao: string };

/** Meios aceitos no vínculo (IT 2026.001). Cartão não entra. */
export const MEIOS_VINCULO = [
  { value: "15", label: "15 — Boleto" },
  { value: "17", label: "17 — Pix QRCode" },
  { value: "18", label: "18 — TED" },
  { value: "20", label: "20 — Pix chave ou QRCode estático" },
  { value: "23", label: "23 — Pix automático" },
  { value: "24", label: "24 — TEF / booktransfer" },
];

const vazio = (): Edicao => ({ id_transacao: "", meio: "17", cnpj_receb: "", cnpj_base_psp: "", valor: "", observacao: "" });

/** Transações de pagamento iniciadas antes da nota (Pix, boleto, TED), para o vínculo do grupo YC da NF-e e da NFC-e (X-36). */
export function TransacoesPagamento() {
  const can = useCan();
  const me = useMe();
  const qc = useQueryClient();
  const toast = useToast();
  const { confirm, node } = useConfirm();
  const [q, setQ] = useState("");
  const [status, setStatus] = useState("");
  const [de, setDe] = useState("");
  const [ate, setAte] = useState("");
  const [edit, setEdit] = useState<Edicao | null>(null);
  const [erros, setErros] = useState<Record<string, string>>({});
  const irParaErro = useIrParaErro(undefined, RAIZ_CAMADA);
  const lojaId = me.data?.loja_atual.id;
  // ROB-30: situação e período vão para a API (a lista é paginada; filtrar no navegador veria só as páginas carregadas)
  const query = { q: q || undefined, situacao: (status || undefined) as "livre" | "vinculada" | undefined, de: de || undefined, ate: ate || undefined };
  const lista = useListaPaginada(["fiscal-transacoes-pagamento", lojaId, query], (page, per_page) => api.call(api.client.GET("/fiscal/transacoes-pagamento", { params: { query: { ...query, page, per_page } } })));
  const invalidar = () => {
    qc.invalidateQueries({ queryKey: ["fiscal-transacoes-pagamento"] });
    qc.invalidateQueries({ queryKey: ["fiscal-pix-inter"] });
    qc.invalidateQueries({ queryKey: ["fiscal-vinculo-prontidao"] });
  };
  // «Pix do Inter»: cobranças pagas que o Nitrous já guarda; só aparece com a conta do Inter configurada.
  // Como a lista acima: a requisição vale para a loja atual e a chave leva o lojaId para trocar de cache ao mudar de loja.
  const pixInter = useQuery({
    queryKey: ["fiscal-pix-inter", lojaId],
    queryFn: () => api.call(api.client.GET("/fiscal/transacoes-pagamento/pix-inter", {})),
  });
  const [escolhendoPix, setEscolhendoPix] = useState(false);
  const usarPix = async (p: Schemas["PixInterPago"]) => {
    try {
      await api.call(api.client.POST("/fiscal/transacoes-pagamento", { body: { banco_api_pix_id: p.id } }));
      toast("Transação cadastrada a partir do Pix do Inter");
      invalidar();
      if ((pixInter.data?.items.length ?? 0) <= 1) setEscolhendoPix(false);
    } catch (err) {
      toast(msgErro(err, "Não foi possível cadastrar."), "erro");
    }
  };
  const itens = lista.data?.items ?? [];
  const abrir = () => (setErros({}), setEdit(vazio()));
  const salvar = async () => {
    if (!edit) return;
    try {
      await api.call(
        api.client.POST("/fiscal/transacoes-pagamento", {
          body: {
            id_transacao: edit.id_transacao.trim(),
            meio: edit.meio as "17",
            cnpj_receb: edit.cnpj_receb || undefined,
            cnpj_base_psp: edit.cnpj_base_psp.trim() || undefined,
            valor: decimalApi(edit.valor) || undefined,
            origem: "manual",
            observacao: edit.observacao.trim() || undefined,
          },
        }),
      );
      toast("Transação cadastrada");
      setEdit(null);
      invalidar();
    } catch (err) {
      if (err instanceof ApiError) {
        setErros(err.fields);
        toast(Object.values(err.fields)[0] ?? err.message, "erro");
        if (temErrosDeCampo(err)) irParaErro();
      } else toast("Não foi possível salvar.", "erro");
    }
  };
  const { executar, ocupado } = useAcaoUnica(salvar); // ROB-85: o duplo clique não manda dois pedidos
  const excluir = async (t: Transacao) => {
    if (!(await confirm("Excluir a transação?", `«${t.id_transacao}» sai da lista. Transação que está numa nota fiscal não pode ser excluída.`, "Excluir", true))) return;
    try {
      await api.call(api.client.DELETE("/fiscal/transacoes-pagamento/{id}", { params: { path: { id: t.id } } }));
      toast("Transação excluída");
      invalidar();
    } catch (err) {
      toast(msgErroSimples(err, "Não foi possível excluir."), "erro");
    }
  };

  return (
    <>
      <div className="fis-banner" data-testid="transacoes-ajuda">
        Pix, boleto ou TED iniciados antes da nota ficam aqui. Com a chave «Vincular pagamento à nota» ligada nas configurações, a transação escolhida no pagamento da nota vai no XML. Cartão não entra. Loja: <b>{me.data?.loja_atual.nome}</b>.
        {can("fiscal.auxiliares.criar") && (
          <button className="btn primary" onClick={abrir} data-testid="nova-transacao">
            <Plus className="ic" />
            Nova transação
          </button>
        )}
        {can("fiscal.auxiliares.criar") && pixInter.data?.conta_configurada && (
          <button className="btn" onClick={() => setEscolhendoPix(true)} data-testid="pix-inter-abrir">
            <Bank className="ic" />
            Pix do Inter
          </button>
        )}
      </div>
      <div className="toolbar">
        <CampoBusca
          valor={q} aoMudar={setQ} rotulo="Buscar transação" placeholder="Buscar por identificador ou CNPJ"
          sugestoes={{
            buscar: async (t, signal) => (await api.call(api.client.GET("/fiscal/transacoes-pagamento", { params: { query: { ...query, q: t, page: 1, per_page: MAX_SUGESTOES } }, signal }))).items ?? [],
            linha: (x) => ({ titulo: x.id_transacao, detalhe: [x.meio_nome, dataBR(x.criado_em)].filter(Boolean).join(" · "), colunas: [{ titulo: "Valor", valor: brl(x.valor) }] }),
            abrir: (x) => setQ(x.id_transacao),
          }}
        />
        <Select
          value={status}
          onChange={(e) => setStatus(e.target.value)}
          placeholder="Todas"
          options={[
            { value: "livre", label: "Livres" },
            { value: "vinculada", label: "Vinculadas a nota" },
          ]}
          aria-label="Situação da transação"
        />
        <Input type="date" value={de} onChange={(e) => setDe(e.target.value)} aria-label="Criadas a partir de" />
        <Input type="date" value={ate} onChange={(e) => setAte(e.target.value)} aria-label="Criadas até" />
      </div>
      <AvisoAtualizar q={lista} />
      <CorpoDaLista
        q={lista}
        oque="as transações de pagamento"
        vazio={itens.length === 0 ? <Empty title="Nenhuma transação" text="Cadastre o Pix, o boleto ou a TED iniciados antes da nota para vinculá-los ao pagamento." /> : null}
      >
        <div className="table-wrap">
          <TabelaResponsiva rotulo="Transações de pagamento" semEnvoltorioDesktop>
            <table>
              <thead>
                <tr>
                  <th>Identificador</th>
                  <th>Meio</th>
                  <th>Recebedor</th>
                  <th>Valor</th>
                  <th>Criada em</th>
                  <th>Situação</th>
                  <ThAcoes />
                </tr>
              </thead>
              <tbody>
                {itens.map((t) => (
                  <tr key={t.id} data-testid="linha-transacao">
                    <td>
                      <b>{t.id_transacao}</b>
                    </td>
                    <td>{t.meio_nome}</td>
                    <td className="num">{formatDoc(t.cnpj_receb)}</td>
                    <td className="num">{t.valor ? brl(t.valor) : "—"}</td>
                    <td className="num">{dataBR(t.criado_em)}</td>
                    <td>
                      <Selo s={t.em_notas > 0 ? { nome: "Em nota", cor: "verde" } : { nome: "Livre", cor: "cinza" }} />
                    </td>
                    <td>
                      <div className="row-act">
                        {can("fiscal.auxiliares.excluir") && (
                          <>
                          <button className="icon-btn" onClick={() => excluir(t)} disabled={t.em_notas > 0} title={t.em_notas > 0 ? "Está numa nota fiscal" : undefined} aria-describedby={t.em_notas > 0 ? `excluir-motivo-${t.id}` : undefined} aria-label={t.em_notas > 0 ? `Excluir ${t.id_transacao} indisponível: está numa nota fiscal` : `Excluir ${t.id_transacao}`}>
                            <Trash className="ic" />
                          </button>
                          {t.em_notas > 0 && <Motivo id={`excluir-motivo-${t.id}`}>Está numa nota fiscal</Motivo>}
                          </>
                        )}
                      </div>
                    </td>
                  </tr>
                ))}
              </tbody>
            </table>
          </TabelaResponsiva>
        </div>
      </CorpoDaLista>
      <div className="table-foot">
        <span>
          Registros · <b>{itens.length}</b> exibidos
        </span>
      </div>
      <CarregarMais lista={lista} />
      <Modal
        open={!!edit}
        onClose={() => setEdit(null)}
        title="Nova transação de pagamento"
        footer={
          <>
            <button className="btn ghost" onClick={() => setEdit(null)}>
              Cancelar
            </button>
            <button className="btn primary" onClick={executar} disabled={ocupado} aria-busy={ocupado} data-testid="salvar-transacao">
              Cadastrar
            </button>
          </>
        }
      >
        {edit && (
          <div className="fis-modal-grid">
            <Field label="Meio de pagamento" req error={erros.meio}>
              <Select value={edit.meio} onChange={(e) => setEdit({ ...edit, meio: e.target.value })} options={MEIOS_VINCULO} aria-label="Meio de pagamento" />
            </Field>
            <Field label="Identificador da transação" req hint="Txid do Pix, nosso número do boleto... (2 a 35 caracteres)" error={erros.id_transacao}>
              <Input value={edit.id_transacao} maxLength={35} onChange={(e) => setEdit({ ...edit, id_transacao: e.target.value })} aria-label="Identificador da transação" />
            </Field>
            <Field label="CNPJ do recebedor" hint="Vazio usa o CNPJ da loja" error={erros.cnpj_receb}>
              <Input className="num" value={edit.cnpj_receb} onChange={(e) => setEdit({ ...edit, cnpj_receb: maskCNPJ(e.target.value) })} inputMode="text" aria-label="CNPJ do recebedor" />
            </Field>
            <Field label="Base do CNPJ do PSP" req hint="8 caracteres da instituição que recebe (Banco Inter: 00416968)" error={erros.cnpj_base_psp}>
              <Input className="num" value={edit.cnpj_base_psp} maxLength={8} onChange={(e) => setEdit({ ...edit, cnpj_base_psp: e.target.value.toUpperCase() })} aria-label="Base do CNPJ do PSP" />
            </Field>
            <Field label="Valor (R$)" hint="Opcional, para conferência" error={erros.valor}>
              <Input kind="decimal" className="num" inputMode="decimal" value={edit.valor} onChange={(e) => setEdit({ ...edit, valor: e.target.value })} aria-label="Valor da transação" />
            </Field>
            <Field label="Observação" hint="Opcional" error={erros.observacao}>
              <Input value={edit.observacao} maxLength={200} onChange={(e) => setEdit({ ...edit, observacao: e.target.value })} aria-label="Observação" />
            </Field>
          </div>
        )}
      </Modal>
      <Modal
        open={escolhendoPix}
        onClose={() => setEscolhendoPix(false)}
        title="Pix do Inter pagos"
        footer={
          <button className="btn ghost" onClick={() => setEscolhendoPix(false)}>
            Fechar
          </button>
        }
      >
        {estadoDaLista(pixInter, false) === "erro" ? (
          <ErroCarregar q={pixInter} oque="os Pix do Inter" />
        ) : (pixInter.data?.items.length ?? 0) === 0 ? (
          <Empty title="Nenhum Pix pago sem transação" text="As cobranças Pix do Inter pagas e ainda não cadastradas aparecem aqui." />
        ) : (
          <ul className="fis-modal-grid" style={{ listStyle: "none", margin: 0, padding: 0 }} data-testid="lista-pix-inter">
            {pixInter.data?.items.map((p) => (
              <li key={p.id} data-testid="linha-pix-inter" style={{ display: "flex", flexWrap: "wrap", gap: 8, alignItems: "center", justifyContent: "space-between" }}>
                <span>
                  <b>{p.id_transacao}</b>
                  <br />
                  <small>
                    {brl(p.valor_pago || p.valor)}
                    {p.pago_em ? ` · pago em ${dataBR(`${p.pago_em}T12:00:00`)}` : ""}
                  </small>
                </span>
                <button className="btn primary" onClick={() => usarPix(p)} aria-label={`Usar o Pix ${p.id_transacao}`}>
                  Usar
                </button>
              </li>
            ))}
          </ul>
        )}
      </Modal>
      {node}
    </>
  );
}

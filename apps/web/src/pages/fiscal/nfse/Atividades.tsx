import { msgErroSimples, msgCampos, temErrosDeCampo } from "../../../lib/erro";
import { acaoConflitoDeEdicao } from "../../../lib/versao-edicao";
import { ApiError } from "@nitrous/api-client";
import { PencilSimple, Plus, Trash } from "@phosphor-icons/react";
import { useQuery, useQueryClient } from "@tanstack/react-query";
import { useState } from "react";
import { api, useCan, useMe } from "../../../lib/session";
import { decimalApi, virgula } from "../../../lib/numeros";
import { Empty, Field, Input, Modal, Switch, useConfirm, useToast, ThAcoes } from "../../../ui/ui";
import { CorpoDaLista } from "../../../ui/CorpoDaLista";
import { AvisoAtualizar, ErroApoio } from "../../../ui/ErroCarregar";
import { OQUE } from "../../../lib/nomes-apoio";
import { RAIZ_CAMADA, useIrParaErro } from "../../../lib/ir-para-erro";
import { FiscalTabs } from "../comum";
import { EscolhaIBSCBS } from "./EscolhaIBSCBS";
import { enviaIBSCBS, NfseTabs, useConfigNFSe, type AtividadeServico } from "./comum";
import { digits } from "../../../lib/format";
import { useDebouncedValor } from "../../../lib/debounce";
import { CampoBusca, MAX_SUGESTOES } from "../../../ui/CampoBusca";

type Edit = { id?: string; versao?: string; nome: string; codigo_tributacao: string; codigo_municipal: string; nbs: string; ibscbs_ind_op: string; ibscbs_class_trib: string; cnae: string; descricao: string; aliquota_iss: string; ativa: boolean };
const nova = (): Edit => ({ nome: "", codigo_tributacao: "", codigo_municipal: "", nbs: "", ibscbs_ind_op: "", ibscbs_class_trib: "", cnae: "", descricao: "", aliquota_iss: "", ativa: true });

/** Atividades de serviço: o formulário da NFS-e preenche os códigos e a alíquota a partir delas. */
export function AtividadesServico() {
  const can = useCan();
  const toast = useToast();
  const qc = useQueryClient();
  const { confirm, node } = useConfirm();
  const me = useMe();
  const config = useConfigNFSe(me.data?.loja_atual.id);
  const [q, setQ] = useState("");
  const busca = useDebouncedValor(q, 250);
  const [edit, setEdit] = useState<Edit | null>(null);
  const [erros, setErros] = useState<Record<string, string>>({});
  const irParaErro = useIrParaErro(undefined, RAIZ_CAMADA);
  const [salvando, setSalvando] = useState(false);
  const editavel = can("fiscal.auxiliares.editar");
  const podeCriar = can("fiscal.auxiliares.criar|fiscal.auxiliares.editar"); // MCP-65: criar aceita «criar» ou «editar»
  const lista = useQuery({ queryKey: ["nfse-atividades-lista", busca], queryFn: () => api.call(api.client.GET("/fiscal/nfse/atividades", { params: { query: { q: busca || undefined, per_page: 200 } } })) });
  const itens = lista.data?.items ?? [];
  const invalidar = () => {
    qc.invalidateQueries({ queryKey: ["nfse-atividades-lista"] });
    qc.invalidateQueries({ queryKey: ["nfse-atividades"] });
  };
  const e = (k: string) => erros[k];

  const abrir = (a?: AtividadeServico) => {
    setErros({});
    setEdit(a ? { id: a.id, versao: a.atualizado_em, nome: a.nome, codigo_tributacao: a.codigo_tributacao, codigo_municipal: a.codigo_municipal, nbs: a.nbs, ibscbs_ind_op: a.ibscbs_ind_op, ibscbs_class_trib: a.ibscbs_class_trib, cnae: a.cnae, descricao: a.descricao, aliquota_iss: Number(a.aliquota_iss) ? virgula(a.aliquota_iss) : "", ativa: a.ativa } : nova());
  };
  const salvar = async () => {
    if (!edit) return;
    setSalvando(true);
    setErros({});
    const body = { versao: edit.versao, nome: edit.nome.trim(), codigo_tributacao: edit.codigo_tributacao, codigo_municipal: edit.codigo_municipal, nbs: edit.nbs, ibscbs_ind_op: edit.ibscbs_ind_op || undefined, ibscbs_class_trib: edit.ibscbs_class_trib || undefined, cnae: edit.cnae, descricao: edit.descricao, aliquota_iss: decimalApi(edit.aliquota_iss), ativa: edit.ativa };
    try {
      if (edit.id) await api.call(api.client.PUT("/fiscal/nfse/atividades/{id}", { params: { path: { id: edit.id } }, body }));
      else await api.call(api.client.POST("/fiscal/nfse/atividades", { body }));
      invalidar();
      toast(edit.id ? "Atividade atualizada" : "Atividade criada");
      setEdit(null);
    } catch (err) {
      if (err instanceof ApiError) {
        setErros(err.fields);
        toast(msgCampos(err), "erro", acaoConflitoDeEdicao(err));
        if (temErrosDeCampo(err)) irParaErro();
      } else toast("Não foi possível salvar agora.", "erro");
    } finally {
      setSalvando(false);
    }
  };
  const excluir = async (a: AtividadeServico) => {
    if (!(await confirm(`Excluir a atividade "${a.nome}"?`, "Se já foi usada em alguma nota, desative em vez de excluir.", "Excluir", true))) return;
    try {
      await api.call(api.client.DELETE("/fiscal/nfse/atividades/{id}", { params: { path: { id: a.id } } }));
      invalidar();
      toast("Atividade excluída");
    } catch (err) {
      toast(msgErroSimples(err, "Não foi possível excluir."), "erro");
    }
  };

  return (
    <>
      <div className="page-head reveal">
        <div>
          <div className="eyebrow">Fiscal</div>
          <h1>Atividades de serviço</h1>
        </div>
        <div className="actions">
          {podeCriar && (
            <button className="btn primary" onClick={() => abrir()} data-testid="nova-atividade">
              <Plus className="ic" />
              Nova atividade de serviço
            </button>
          )}
        </div>
      </div>
      <FiscalTabs />
      <NfseTabs />
      {/* UX-51: a configuração da NFS-e liga o bloco do IBS/CBS na janela da atividade; sem ela o bloco sumia calado */}
      <ErroApoio consultas={[[config, OQUE.configNFSe]]} />
      <div className="toolbar reveal">
        <CampoBusca
          valor={q} aoMudar={setQ} rotulo="Buscar atividade" placeholder="Nome, código ou CNAE"
          sugestoes={{
            buscar: async (t, signal) => (await api.call(api.client.GET("/fiscal/nfse/atividades", { params: { query: { q: t, per_page: MAX_SUGESTOES } }, signal }))).items ?? [],
            linha: (a) => ({ titulo: a.nome, detalhe: [a.codigo_tributacao, a.cnae && `CNAE ${a.cnae}`].filter(Boolean).join(" · ") }),
            abrir: (a) => (can("fiscal.auxiliares.editar") ? abrir(a) : setQ(a.nome)),
          }}
        />
      </div>
      <AvisoAtualizar q={lista} />
      <CorpoDaLista
        q={lista}
        oque="as atividades de serviço"
        vazio={itens.length === 0 ? <Empty title="Nenhuma atividade de serviço" text="Cadastre os serviços que a loja presta: o formulário da NFS-e preenche o código de tributação, o NBS, o CNAE e a alíquota do ISS." /> : null}
      >
        <div className="table-wrap reveal">
          <table aria-label="Atividades de serviço" className="cartoes-cel">
            <thead>
              <tr>
                <th>Atividade</th>
                <th>Cód. tributação</th>
                <th>Cód. municipal</th>
                <th>NBS</th>
                <th>CNAE</th>
                <th className="r">ISS %</th>
                <th>Situação</th>
                <ThAcoes />
              </tr>
            </thead>
            <tbody>
              {itens.map((a, k) => (
                <tr key={a.id} style={{ ["--i" as string]: k }} data-testid="linha-atividade">
                  <td data-label="Atividade">
                    <b>{a.nome}</b>
                    {a.descricao && <small className="muted" style={{ display: "block" }}>{a.descricao}</small>}
                  </td>
                  <td data-label="Cód. tributação" className="mono">{a.codigo_tributacao}</td>
                  <td data-label="Cód. municipal" className="mono">{a.codigo_municipal || "—"}</td>
                  <td data-label="NBS" className="mono">{a.nbs || "—"}</td>
                  <td data-label="CNAE" className="mono">{a.cnae || "—"}</td>
                  <td data-label="ISS %" className="r num">{virgula(a.aliquota_iss)}</td>
                  <td data-label="Situação">
                    <span className={`status sit-${a.ativa ? "verde" : "cinza"}`}>{a.ativa ? "Ativa" : "Inativa"}</span>
                  </td>
                  <td>
                    {editavel && (
                      <div className="row-act">
                        <button className="icon-btn" onClick={() => abrir(a)} aria-label={`Editar ${a.nome}`}>
                          <PencilSimple className="ic" />
                        </button>
                        <button className="icon-btn" onClick={() => excluir(a)} aria-label={`Excluir ${a.nome}`}>
                          <Trash className="ic" />
                        </button>
                      </div>
                    )}
                  </td>
                </tr>
              ))}
            </tbody>
          </table>
        </div>
      </CorpoDaLista>
      <Modal
        open={!!edit}
        onClose={() => setEdit(null)}
        title={edit?.id ? "Editar atividade de serviço" : "Nova atividade de serviço"}
        wide
        footer={
          <>
            <button className="btn ghost" onClick={() => setEdit(null)}>
              Cancelar
            </button>
            <button className="btn primary" onClick={salvar} disabled={salvando || !edit?.nome.trim()} data-testid="salvar-atividade">
              {salvando ? "Salvando…" : "Salvar"}
            </button>
          </>
        }
      >
        {edit && (
          <div className="fgrid g2">
            <Field label="Nome da atividade" req span={2} error={e("nome")}>
              <Input value={edit.nome} onChange={(ev) => setEdit({ ...edit, nome: ev.target.value })} aria-label="Nome da atividade" data-testid="atividade-nome" />
            </Field>
            <Field label="Código de tributação nacional" req hint="6 números, ex.: 010101" error={e("codigo_tributacao")}>
              <Input className="num" value={edit.codigo_tributacao} onChange={(ev) => setEdit({ ...edit, codigo_tributacao: digits(ev.target.value, 6) })} aria-label="Código de tributação nacional" data-testid="atividade-codigo" />
            </Field>
            <Field label="Código de tributação municipal" hint="3 números, se o município exigir" error={e("codigo_municipal")}>
              <Input className="num" value={edit.codigo_municipal} onChange={(ev) => setEdit({ ...edit, codigo_municipal: digits(ev.target.value, 3) })} aria-label="Código de tributação municipal" />
            </Field>
            <Field label="Código NBS" hint="9 números" error={e("nbs")}>
              <Input className="num" value={edit.nbs} onChange={(ev) => setEdit({ ...edit, nbs: digits(ev.target.value, 9) })} aria-label="Código NBS" />
            </Field>
            <EscolhaIBSCBS
              nbs={edit.nbs}
              indOp={edit.ibscbs_ind_op}
              classTrib={edit.ibscbs_class_trib}
              onChange={(i, c) => setEdit((x) => (x ? { ...x, ibscbs_ind_op: i, ibscbs_class_trib: c } : x))}
              ativo={enviaIBSCBS(config.data)}
              erro={e("ibscbs_class_trib") ?? e("ibscbs_ind_op")}
              testid="atividade-ibscbs"
            />
            <Field label="CNAE" hint="7 números" error={e("cnae")}>
              <Input className="num" value={edit.cnae} onChange={(ev) => setEdit({ ...edit, cnae: digits(ev.target.value, 7) })} aria-label="CNAE" />
            </Field>
            <Field label="% Alíquota do ISS" error={e("aliquota_iss")}>
              <Input className="num" value={edit.aliquota_iss} onChange={(ev) => setEdit({ ...edit, aliquota_iss: ev.target.value })} placeholder="0,00" aria-label="Alíquota do ISS" data-testid="atividade-aliquota" />
            </Field>
            <Field label="Descrição da atividade" span={2} error={e("descricao")}>
              <Input value={edit.descricao} onChange={(ev) => setEdit({ ...edit, descricao: ev.target.value })} aria-label="Descrição da atividade" />
            </Field>
            <div style={{ gridColumn: "1 / -1" }}>
              <Switch checked={edit.ativa} onChange={(v) => setEdit({ ...edit, ativa: v })} label="Atividade ativa (disponível para seleção na nota)" />
            </div>
          </div>
        )}
      </Modal>
      {node}
    </>
  );
}

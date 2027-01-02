import { PencilSimple, Plus, Trash } from "@phosphor-icons/react";
import { lazy } from "react";
import { VistaPorModo } from "../../../lib/estado-da-tela";
import { api } from "../../../lib/session";
import { virgula } from "../../../lib/numeros";
import { Empty, Field, Input, Modal, Switch, ThAcoes } from "../../../ui/ui";
import { CorpoDaLista } from "../../../ui/CorpoDaLista";
import { AvisoAtualizar, ErroApoio } from "../../../ui/ErroCarregar";
import { OQUE } from "../../../lib/nomes-apoio";
import { FiscalTabs } from "../comum";
import { EscolhaIBSCBS } from "./EscolhaIBSCBS";
import { enviaIBSCBS, NfseTabs } from "./comum";
import { digits } from "../../../lib/format";
import { CampoBusca, MAX_SUGESTOES } from "../../../ui/CampoBusca";
import { useAtividadesServico } from "./nfseRegras";

const AtividadesCelular = lazy(() => import("../celular/AtividadesCelular"));

/** Atividades de serviço: o formulário da NFS-e preenche os códigos e a alíquota a partir delas. */
export function AtividadesServico() {
  return <VistaPorModo celular={<AtividadesCelular />} mesa={<AtividadesServicoDeMesa />} />;
}

function AtividadesServicoDeMesa() {
  const s = useAtividadesServico();
  const e = (k: string) => s.erros[k];

  return (
    <>
      <div className="page-head reveal">
        <div>
          <div className="eyebrow">Fiscal</div>
          <h1>Atividades de serviço</h1>
        </div>
        <div className="actions">
          {s.podeCriar && (
            <button className="btn primary" onClick={() => s.abrir()} data-testid="nova-atividade">
              <Plus className="ic" />
              Nova atividade de serviço
            </button>
          )}
        </div>
      </div>
      <FiscalTabs />
      <NfseTabs />
      {/* UX-51: a configuração da NFS-e liga o bloco do IBS/CBS na janela da atividade; sem ela o bloco sumia calado */}
      <ErroApoio consultas={[[s.config, OQUE.configNFSe]]} />
      <div className="toolbar reveal">
        <CampoBusca
          valor={s.q} aoMudar={s.setQ} rotulo="Buscar atividade" placeholder="Nome, código ou CNAE"
          sugestoes={{
            buscar: async (t, signal) => (await api.call(api.client.GET("/fiscal/nfse/atividades", { params: { query: { q: t, per_page: MAX_SUGESTOES } }, signal }))).items ?? [],
            linha: (a) => ({ titulo: a.nome, detalhe: [a.codigo_tributacao, a.cnae && `CNAE ${a.cnae}`].filter(Boolean).join(" · ") }),
            abrir: (a) => (s.can("fiscal.auxiliares.editar") ? s.abrir(a) : s.setQ(a.nome)),
          }}
        />
      </div>
      <AvisoAtualizar q={s.lista} />
      <CorpoDaLista
        q={s.lista}
        oque="as atividades de serviço"
        vazio={s.itens.length === 0 ? <Empty title="Nenhuma atividade de serviço" text="Cadastre os serviços que a loja presta: o formulário da NFS-e preenche o código de tributação, o NBS, o CNAE e a alíquota do ISS." /> : null}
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
              {s.itens.map((a, k) => (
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
                    {s.editavel && (
                      <div className="row-act">
                        <button className="icon-btn" onClick={() => s.abrir(a)} aria-label={`Editar ${a.nome}`}>
                          <PencilSimple className="ic" />
                        </button>
                        <button className="icon-btn" onClick={() => void s.excluir(a)} aria-label={`Excluir ${a.nome}`}>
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
        open={!!s.edit}
        onClose={s.fechar}
        title={s.edit?.id ? "Editar atividade de serviço" : "Nova atividade de serviço"}
        wide
        footer={
          <>
            <button className="btn ghost" onClick={s.fechar}>
              Cancelar
            </button>
            <button className="btn primary" onClick={() => void s.salvar()} disabled={s.salvando || !s.edit?.nome.trim()} data-testid="salvar-atividade">
              {s.salvando ? "Salvando…" : "Salvar"}
            </button>
          </>
        }
      >
        {s.edit && (
          <div className="fgrid g2">
            <Field label="Nome da atividade" req span={2} error={e("nome")}>
              <Input value={s.edit.nome} onChange={(ev) => s.setEdit({ ...s.edit!, nome: ev.target.value })} aria-label="Nome da atividade" data-testid="atividade-nome" />
            </Field>
            <Field label="Código de tributação nacional" req hint="6 números, ex.: 010101" error={e("codigo_tributacao")}>
              <Input className="num" value={s.edit.codigo_tributacao} onChange={(ev) => s.setEdit({ ...s.edit!, codigo_tributacao: digits(ev.target.value, 6) })} aria-label="Código de tributação nacional" data-testid="atividade-codigo" />
            </Field>
            <Field label="Código de tributação municipal" hint="3 números, se o município exigir" error={e("codigo_municipal")}>
              <Input className="num" value={s.edit.codigo_municipal} onChange={(ev) => s.setEdit({ ...s.edit!, codigo_municipal: digits(ev.target.value, 3) })} aria-label="Código de tributação municipal" />
            </Field>
            <Field label="Código NBS" hint="9 números" error={e("nbs")}>
              <Input className="num" value={s.edit.nbs} onChange={(ev) => s.setEdit({ ...s.edit!, nbs: digits(ev.target.value, 9) })} aria-label="Código NBS" />
            </Field>
            <EscolhaIBSCBS
              nbs={s.edit.nbs}
              indOp={s.edit.ibscbs_ind_op}
              classTrib={s.edit.ibscbs_class_trib}
              onChange={(i, c) => s.setEdit((x) => (x ? { ...x, ibscbs_ind_op: i, ibscbs_class_trib: c } : x))}
              ativo={enviaIBSCBS(s.config.data)}
              erro={e("ibscbs_class_trib") ?? e("ibscbs_ind_op")}
              testid="atividade-ibscbs"
            />
            <Field label="CNAE" hint="7 números" error={e("cnae")}>
              <Input className="num" value={s.edit.cnae} onChange={(ev) => s.setEdit({ ...s.edit!, cnae: digits(ev.target.value, 7) })} aria-label="CNAE" />
            </Field>
            <Field label="% Alíquota do ISS" error={e("aliquota_iss")}>
              <Input className="num" value={s.edit.aliquota_iss} onChange={(ev) => s.setEdit({ ...s.edit!, aliquota_iss: ev.target.value })} placeholder="0,00" aria-label="Alíquota do ISS" data-testid="atividade-aliquota" />
            </Field>
            <Field label="Descrição da atividade" span={2} error={e("descricao")}>
              <Input value={s.edit.descricao} onChange={(ev) => s.setEdit({ ...s.edit!, descricao: ev.target.value })} aria-label="Descrição da atividade" />
            </Field>
            <div style={{ gridColumn: "1 / -1" }}>
              <Switch checked={s.edit.ativa} onChange={(v) => s.setEdit({ ...s.edit!, ativa: v })} label="Atividade ativa (disponível para seleção na nota)" />
            </div>
          </div>
        )}
      </Modal>
      {s.node}
    </>
  );
}

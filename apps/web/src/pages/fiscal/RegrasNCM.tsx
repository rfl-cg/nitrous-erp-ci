import { PencilSimple, Plus, Trash } from "@phosphor-icons/react";
import { contagem, digits, formatarNCM } from "../../lib/format";
import { api } from "../../lib/session";
import { CampoNCM } from "../../ui/CodigosOficiais";
import { CorpoDaLista } from "../../ui/CorpoDaLista";
import { AvisoAtualizar, ErroApoio, estadoDaLista } from "../../ui/ErroCarregar";
import { CarregarMais, TabelaResponsiva } from "../../ui/ListaCartoes";
import { Empty, Field, Input, Modal, ThAcoes } from "../../ui/ui";
import { RegrasFiscais } from "../itens/ItemForm";
import { CampoBusca, MAX_SUGESTOES } from "../../ui/CampoBusca";
import { errosDoEditorNCM, useRegrasNCMAux } from "./auxiliaresRegras";

/** Regras fiscais por NCM (nota-55): valem para o produto sem regra própria nem do grupo dele. */
export function RegrasNCM() {
  const { can, recursos, q, setQ, edit, setEdit, erros, lista, abrir, fechar, salvar: executar, ocupado, excluir, node } = useRegrasNCMAux(false);
  const itens = lista.data?.items ?? [];

  return (
    <>
      <div className="fis-banner">
        Ordem de aplicação: prevalece a regra do produto; na ausência dela, a do grupo do produto; na ausência de ambas, a do NCM. Sem nenhuma, a nota segue a natureza de operação.
        {recursos.data && !recursos.data.regras_ncm && <b> As regras por NCM estão desativadas: podem ser cadastradas, mas não são aplicadas às notas. O administrador da empresa pode ativá-las em Configurações.</b>}
        {can("fiscal.auxiliares.criar") && (
          <button className="btn primary" onClick={() => abrir()}>
            <Plus className="ic" />
            Nova regra por NCM
          </button>
        )}
      </div>
      <div className="toolbar">
        <CampoBusca
          valor={q} aoMudar={setQ} rotulo="Buscar regra por NCM" placeholder="Buscar por NCM ou grupo de tributação"
          sugestoes={{
            buscar: async (t, signal) => (await api.call(api.client.GET("/fiscal/regras-ncm", { params: { query: { q: t, page: 1, per_page: MAX_SUGESTOES } }, signal }))).items ?? [],
            linha: (r) => ({ titulo: `NCM ${formatarNCM(r.ncm)}` }),
            abrir: (r) => (can("fiscal.auxiliares.editar") ? abrir(r) : setQ(r.ncm)),
          }}
        />
      </div>
      <ErroApoio consultas={[[recursos, "os recursos da NF-e"]]} />
      <AvisoAtualizar q={lista} />
      <CorpoDaLista q={lista} oque="as regras por NCM" vazio={itens.length === 0 ? <Empty title="Nenhuma regra por NCM" text="Cadastre a regra de um NCM para não repeti-la em cada produto." /> : null}>
        <div className="table-wrap">
          <TabelaResponsiva rotulo="Regras por NCM" paginada semEnvoltorioDesktop>
            <table>
              <thead>
                <tr>
                  <th>NCM</th>
                  <th>Grupos de tributação</th>
                  <th>Produtos</th>
                  <ThAcoes />
                </tr>
              </thead>
              <tbody>
                {itens.map((r) => (
                  <tr key={r.id} data-testid="linha-regra-ncm">
                    <td className="mono">
                      <b>{formatarNCM(r.ncm)}</b>
                    </td>
                    <td>{[...new Set(r.regras.map((x) => x.grupo_tributacao))].join(", ")}</td>
                    <td className="num">{r.produtos}</td>
                    <td>
                      <div className="row-act">
                        {can("fiscal.auxiliares.editar") && (
                          <button className="icon-btn" onClick={() => abrir(r)} aria-label={`Editar regra do NCM ${formatarNCM(r.ncm)}`}>
                            <PencilSimple className="ic" />
                          </button>
                        )}
                        {can("fiscal.auxiliares.excluir") && (
                          <button className="icon-btn" onClick={() => excluir(r)} aria-label={`Excluir regra do NCM ${formatarNCM(r.ncm)}`}>
                            <Trash className="ic" />
                          </button>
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
      {estadoDaLista(lista, itens.length === 0) === "ok" && <CarregarMais lista={lista} />}
      <div className="table-foot">
        <span>{contagem(lista.data?.total ?? 0, "regra", "regras")}</span>
      </div>
      <Modal
        wide
        open={!!edit}
        onClose={fechar}
        title={edit?.id ? "Editar regra por NCM" : "Nova regra por NCM"}
        footer={
          <>
            <button className="btn ghost" onClick={fechar}>
              Cancelar
            </button>
            <button className="btn primary" onClick={executar} disabled={ocupado} aria-busy={ocupado}>
              {edit?.id ? "Atualizar" : "Cadastrar"}
            </button>
          </>
        }
      >
        {edit && (
          <>
            <div className="fis-modal-grid">
              <Field label="NCM" req error={erros.ncm} hint="8 números" como="div">
                <CampoNCM onEscolher={(ncm) => setEdit({ ...edit, ncm })}>
                  <Input className="mono" inputMode="numeric" maxLength={8} value={edit.ncm} onChange={(e) => setEdit({ ...edit, ncm: digits(e.target.value).slice(0, 8) })} aria-label="NCM da regra" />
                </CampoNCM>
              </Field>
            </div>
            {erros.regras && <p className="err">{erros.regras}</p>}
            <RegrasFiscais nome="Regras fiscais do NCM" regras={edit.regras} onChange={(regras) => setEdit({ ...edit, regras })} erros={errosDoEditorNCM(erros)} />
          </>
        )}
      </Modal>
      {node}
    </>
  );
}

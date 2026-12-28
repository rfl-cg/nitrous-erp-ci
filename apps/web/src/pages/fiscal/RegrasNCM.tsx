import { ApiError, type Schemas } from "@nitrous/api-client";
import { PencilSimple, Plus, Trash } from "@phosphor-icons/react";
import { useQueryClient } from "@tanstack/react-query";
import { useState } from "react";
import { msgCampos, msgErroSimples } from "../../lib/erro";
import { contagem, digits, formatarNCM } from "../../lib/format";
import { api, useCan } from "../../lib/session";
import { useListaPaginada } from "../../lib/useListaPaginada";
import { acaoConflitoDeEdicao } from "../../lib/versao-edicao";
import { CampoNCM } from "../../ui/CodigosOficiais";
import { CorpoDaLista } from "../../ui/CorpoDaLista";
import { AvisoAtualizar, ErroApoio, estadoDaLista } from "../../ui/ErroCarregar";
import { CarregarMais, TabelaResponsiva } from "../../ui/ListaCartoes";
import { Empty, Field, Input, Modal, ThAcoes, useConfirm, useToast } from "../../ui/ui";
import { useAcaoUnica } from "../../ui/useAcaoUnica";
import { RegrasFiscais } from "../itens/ItemForm";
import { useRecursosNFe } from "./recursos";
import { CampoBusca, MAX_SUGESTOES } from "../../ui/CampoBusca";

type Regra = Schemas["RegraNCM"];
type Edicao = { id?: string; versao?: string; ncm: string; regras: Schemas["RegraFiscal"][] };

// O editor é o mesmo das regras do produto, que aponta os erros em «regras_fiscais»; o servidor, aqui, em «regras».
const errosDoEditor = (erros: Record<string, string>) => Object.fromEntries(Object.entries(erros).map(([k, v]) => [k.replace(/^regras\[/, "regras_fiscais["), v]));

/** Regras fiscais por NCM (nota-55): valem para o produto sem regra própria nem do grupo dele. */
export function RegrasNCM() {
  const can = useCan();
  const qc = useQueryClient();
  const toast = useToast();
  const { confirm, node } = useConfirm();
  const recursos = useRecursosNFe();
  const [q, setQ] = useState("");
  const [edit, setEdit] = useState<Edicao | null>(null);
  const [erros, setErros] = useState<Record<string, string>>({});
  const lista = useListaPaginada(["fiscal-regras-ncm", q], (page, per_page) => api.call(api.client.GET("/fiscal/regras-ncm", { params: { query: { q: q || undefined, page, per_page } } })));
  const invalidar = () => qc.invalidateQueries({ queryKey: ["fiscal-regras-ncm"] });
  const abrir = (r?: Regra) => {
    setErros({});
    setEdit(r ? { id: r.id, versao: r.atualizado_em, ncm: r.ncm, regras: structuredClone(r.regras) } : { ncm: "", regras: [{ grupo_tributacao: "" }] });
  };
  const salvar = async () => {
    if (!edit) return;
    setErros({});
    try {
      const body = { ncm: edit.ncm, regras: edit.regras, versao: edit.versao };
      const r = edit.id
        ? await api.call(api.client.PUT("/fiscal/regras-ncm/{id}", { params: { path: { id: edit.id } }, body }))
        : await api.call(api.client.POST("/fiscal/regras-ncm", { body }));
      toast(r.avisos?.length ? r.avisos.join(" ") : edit.id ? "Regra atualizada" : "Regra criada", r.avisos?.length ? "erro" : undefined);
      setEdit(null);
      invalidar();
    } catch (err) {
      if (err instanceof ApiError) {
        setErros(err.fields);
        toast(msgCampos(err), "erro", acaoConflitoDeEdicao(err));
      } else toast("Não foi possível salvar.", "erro");
    }
  };
  const { executar, ocupado } = useAcaoUnica(salvar);
  const excluir = async (r: Regra) => {
    if (!(await confirm("Excluir a regra do NCM?", `Os produtos do NCM ${formatarNCM(r.ncm)} sem regra própria passam a seguir a natureza de operação.`, "Excluir", true))) return;
    try {
      await api.call(api.client.DELETE("/fiscal/regras-ncm/{id}", { params: { path: { id: r.id } } }));
      toast("Regra excluída");
      invalidar();
    } catch (err) {
      toast(msgErroSimples(err, "Não foi possível excluir."), "erro");
    }
  };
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
        onClose={() => setEdit(null)}
        title={edit?.id ? "Editar regra por NCM" : "Nova regra por NCM"}
        footer={
          <>
            <button className="btn ghost" onClick={() => setEdit(null)}>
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
            <RegrasFiscais nome="Regras fiscais do NCM" regras={edit.regras} onChange={(regras) => setEdit({ ...edit, regras })} erros={errosDoEditor(erros)} />
          </>
        )}
      </Modal>
      {node}
    </>
  );
}

import { CarregarMais, TabelaResponsiva } from "../../ui/ListaCartoes";
import { CorpoDaLista } from "../../ui/CorpoDaLista";
import { AvisoAtualizar, estadoDaLista } from "../../ui/ErroCarregar";
import { PencilSimple, Plus, Trash } from "@phosphor-icons/react";
import { CnpjStatus } from "../../ui/CnpjStatus";
import { formatDoc, maskCNPJ } from "../../lib/format";
import { api } from "../../lib/session";
import { Empty, Field, Input, Modal, ThAcoes } from "../../ui/ui";
import { CampoBusca, MAX_SUGESTOES } from "../../ui/CampoBusca";
import { useIntermediadoresAux } from "./auxiliaresRegras";

/** Cadastro de intermediadores da transação (marketplace, plataforma de delivery) para o grupo infIntermed da NF-e e da NFC-e (CV-02). */
export function Intermediadores() {
  const { can, q, setQ, edit, setEdit, erros, lista, consulta, abrir, fechar, salvar: executar, ocupado, excluir, node } = useIntermediadoresAux(false);
  const itens = lista.data?.items ?? [];

  return (
    <>
      <div className="fis-banner">
        O intermediador (marketplace, plataforma de delivery) é informado no XML da NF-e e da NFC-e quando a venda é feita no site ou na plataforma dele: o CNPJ e o identificador da sua empresa no intermediador.
        {can("fiscal.auxiliares.criar") && (
          <button className="btn primary" onClick={() => abrir()} data-testid="novo-intermediador">
            <Plus className="ic" />
            Novo intermediador
          </button>
        )}
      </div>
      <div className="toolbar">
        <CampoBusca
          valor={q} aoMudar={setQ} rotulo="Buscar intermediador" placeholder="Buscar por nome, CNPJ ou identificador"
          sugestoes={{
            buscar: async (t, signal) => (await api.call(api.client.GET("/fiscal/intermediadores", { params: { query: { q: t, page: 1, per_page: MAX_SUGESTOES } }, signal }))).items ?? [],
            linha: (i) => ({ titulo: i.nome, detalhe: [formatDoc(i.cnpj), i.id_cad_int_tran].filter(Boolean).join(" · ") }),
            abrir: (i) => (can("fiscal.auxiliares.editar") ? abrir(i) : setQ(i.nome)),
          }}
        />
      </div>
      <AvisoAtualizar q={lista} />
      <CorpoDaLista
        q={lista}
        oque="os intermediadores"
        vazio={itens.length === 0 ? <Empty title="Nenhum intermediador" text="Cadastre o marketplace pelo qual você vende para informá-lo na nota." /> : null}
      >
        <div className="table-wrap">
          <TabelaResponsiva rotulo="Intermediadores" paginada semEnvoltorioDesktop>
            <table>
              <thead>
                <tr>
                  <th>Nome</th>
                  <th>CNPJ</th>
                  <th>Identificador</th>
                  <th>Em notas</th>
                  <ThAcoes />
                </tr>
              </thead>
              <tbody>
                {itens.map((i) => (
                  <tr key={i.id} data-testid="linha-intermediador">
                    <td>
                      <b>{i.nome}</b>
                    </td>
                    <td className="num">{formatDoc(i.cnpj)}</td>
                    <td>{i.id_cad_int_tran}</td>
                    <td className="num">{i.em_notas}</td>
                    <td>
                      <div className="row-act">
                        {can("fiscal.auxiliares.editar") && (
                          <button className="icon-btn" onClick={() => abrir(i)} aria-label={`Editar ${i.nome}`}>
                            <PencilSimple className="ic" />
                          </button>
                        )}
                        {can("fiscal.auxiliares.excluir") && (
                          <button className="icon-btn" onClick={() => excluir(i)} aria-label={`Excluir ${i.nome}`}>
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
        <span>
          Registros · <b>{lista.data?.total ?? 0}</b> no total
        </span>
      </div>
      <Modal
        open={!!edit}
        onClose={fechar}
        title={edit?.id ? "Editar intermediador" : "Novo intermediador"}
        footer={
          <>
            <button className="btn ghost" onClick={fechar}>
              Cancelar
            </button>
            <button className="btn primary" onClick={executar} disabled={ocupado} aria-busy={ocupado} data-testid="salvar-intermediador">
              {edit?.id ? "Atualizar" : "Cadastrar"}
            </button>
          </>
        }
      >
        {edit && (
          <div className="fis-modal-grid">
            <Field label="Nome" req error={erros.nome}>
              <Input value={edit.nome} onChange={(e) => setEdit({ ...edit, nome: e.target.value })} placeholder="Ex.: Mercado Livre" aria-label="Nome do intermediador" />
            </Field>
            <Field como="div" label="CNPJ do intermediador" req error={erros.cnpj}>
              <Input className="num" value={edit.cnpj} onChange={(e) => { setEdit({ ...edit, cnpj: maskCNPJ(e.target.value) }); consulta.digitou(e.target.value); }} inputMode="text" aria-label="CNPJ do intermediador" />
              <CnpjStatus estado={consulta.estado(edit.cnpj)} onBuscarDeNovo={() => consulta.consultar(edit.cnpj)} />
            </Field>
            <Field label="Identificador no intermediador" req hint="O código da sua conta ou loja no marketplace (idCadIntTran)" error={erros.id_cad_int_tran}>
              <Input value={edit.id_cad_int_tran} maxLength={60} onChange={(e) => setEdit({ ...edit, id_cad_int_tran: e.target.value })} aria-label="Identificador no intermediador" />
            </Field>
            <Field label="Canal de venda" hint="Opcional" error={erros.canal}>
              <Input value={edit.canal ?? ""} maxLength={40} onChange={(e) => setEdit({ ...edit, canal: e.target.value })} aria-label="Canal de venda" />
            </Field>
          </div>
        )}
      </Modal>
      {node}
    </>
  );
}

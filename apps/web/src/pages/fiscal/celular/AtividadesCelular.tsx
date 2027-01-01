// Atividades de serviço (NFS-e) no celular (CEL-15B): lista, busca e folha de criação/edição com pergunta ao descartar.
import { Plus, Trash } from "@phosphor-icons/react";
import { useNavigate } from "@tanstack/react-router";
import { digits } from "../../../lib/format";
import { OQUE } from "../../../lib/nomes-apoio";
import { virgula } from "../../../lib/numeros";
import { ehErroDeRede } from "../../../lib/offline/rede";
import { Folha } from "../../../ui/celular/Folha";
import { Linha } from "../../../ui/celular/Linha";
import { BuscaCelular, ListaCelular } from "../../../ui/celular/ListaCelular";
import { Tela } from "../../../ui/celular/Tela";
import { Topo } from "../../../ui/celular/Topo";
import { useFecharComPergunta } from "../../../ui/celular/useFecharComPergunta";
import { ErroApoio } from "../../../ui/ErroCarregar";
import { Button, Empty, Field, Input, Switch } from "../../../ui/ui";
import { enviaIBSCBS, type AtividadeServico } from "../nfse/comum";
import { EscolhaIBSCBS } from "../nfse/EscolhaIBSCBS";
import { useAtividadesServico } from "../nfse/nfseRegras";
import { EstadoSemConexao15B } from "./comum-15b";
import "./cel-15b.css";

function FolhaEditarAtividade({
  s, onExcluir,
}: {
  s: ReturnType<typeof useAtividadesServico>;
  onExcluir?: () => void;
}) {
  const { edit, setEdit, erros, salvando, sujo, fechar, salvar, config } = s;
  const pergunta = useFecharComPergunta(sujo && !salvando, fechar);
  if (!edit) return null;
  const e = (k: string) => erros[k];
  return (
    <>
      <Folha
        aberta
        titulo={edit.id ? "Editar atividade de serviço" : "Nova atividade de serviço"}
        onFechar={pergunta.pedir}
        rodape={
          <div className="f15b-acoes" style={{ width: "100%" }}>
            {edit.id && onExcluir && (
              <Button type="button" className="cel-bt danger alto" onClick={onExcluir}>
                <Trash className="ic" />
                Excluir
              </Button>
            )}
            <Button type="button" className="cel-bt primary alto" carregando={salvando} disabled={salvando || !edit.nome.trim()} onClick={() => void salvar()} data-testid="salvar-atividade">
              Salvar
            </Button>
          </div>
        }
      >
        <span ref={pergunta.ref} hidden />
        <div className="f15b-folha f15b-form">
          <Field label="Nome da atividade" req error={e("nome")}>
            <Input value={edit.nome} onChange={(ev) => setEdit({ ...edit, nome: ev.target.value })} aria-label="Nome da atividade" data-testid="atividade-nome" />
          </Field>
          <div className="f15b-par">
            <Field label="Código de tributação nacional" req hint="6 números, ex.: 010101" error={e("codigo_tributacao")}>
              <Input className="num" inputMode="numeric" value={edit.codigo_tributacao} onChange={(ev) => setEdit({ ...edit, codigo_tributacao: digits(ev.target.value, 6) })} aria-label="Código de tributação nacional" data-testid="atividade-codigo" />
            </Field>
            <Field label="Código municipal" hint="3 números" error={e("codigo_municipal")}>
              <Input className="num" inputMode="numeric" value={edit.codigo_municipal} onChange={(ev) => setEdit({ ...edit, codigo_municipal: digits(ev.target.value, 3) })} aria-label="Código de tributação municipal" />
            </Field>
          </div>
          <div className="f15b-par">
            <Field label="Código NBS" hint="9 números" error={e("nbs")}>
              <Input className="num" inputMode="numeric" value={edit.nbs} onChange={(ev) => setEdit({ ...edit, nbs: digits(ev.target.value, 9) })} aria-label="Código NBS" />
            </Field>
            <Field label="CNAE" hint="7 números" error={e("cnae")}>
              <Input className="num" inputMode="numeric" value={edit.cnae} onChange={(ev) => setEdit({ ...edit, cnae: digits(ev.target.value, 7) })} aria-label="CNAE" />
            </Field>
          </div>
          <EscolhaIBSCBS
            nbs={edit.nbs}
            indOp={edit.ibscbs_ind_op}
            classTrib={edit.ibscbs_class_trib}
            onChange={(i, c) => setEdit((x) => (x ? { ...x, ibscbs_ind_op: i, ibscbs_class_trib: c } : x))}
            ativo={enviaIBSCBS(config.data)}
            erro={e("ibscbs_class_trib") ?? e("ibscbs_ind_op")}
            testid="atividade-ibscbs"
          />
          <Field label="% Alíquota do ISS" error={e("aliquota_iss")}>
            <Input className="num" inputMode="decimal" value={edit.aliquota_iss} onChange={(ev) => setEdit({ ...edit, aliquota_iss: ev.target.value })} placeholder="0,00" aria-label="Alíquota do ISS" data-testid="atividade-aliquota" />
          </Field>
          <Field label="Descrição da atividade" error={e("descricao")}>
            <Input value={edit.descricao} onChange={(ev) => setEdit({ ...edit, descricao: ev.target.value })} aria-label="Descrição da atividade" />
          </Field>
          <div className="f15b-sw-row">
            <div className="f15b-sw-tx">
              <strong>Atividade ativa</strong>
              <small>Disponível para seleção na nota</small>
            </div>
            <Switch checked={edit.ativa} onChange={(v) => setEdit({ ...edit, ativa: v })} label="Atividade ativa (disponível para seleção na nota)" />
          </div>
        </div>
      </Folha>
      {pergunta.node}
    </>
  );
}

export default function AtividadesCelular() {
  const nav = useNavigate();
  const s = useAtividadesServico();
  const semRede = !s.lista.data && (s.lista.isPaused || (s.lista.isError && ehErroDeRede(s.lista.error)));
  const atual = s.edit?.id ? s.itens.find((x) => x.id === s.edit?.id) : undefined;

  const renderLinha = (a: AtividadeServico) => (
    <Linha
      titulo={a.nome}
      secundaria={[a.codigo_tributacao && `Cód. ${a.codigo_tributacao}`, a.nbs && `NBS ${a.nbs}`, a.cnae && `CNAE ${a.cnae}`].filter(Boolean).join(" · ") || a.descricao || undefined}
      valor={`ISS ${virgula(a.aliquota_iss)}%`}
      situacao={{ texto: a.ativa ? "Ativa" : "Inativa", tom: a.ativa ? "sucesso" : "neutro" }}
      aoTocar={s.editavel ? () => s.abrir(a) : undefined}
      abreDialogo={s.editavel}
      seta={s.editavel}
      testid="linha-atividade"
    />
  );

  return (
    <div className="f15b">
      <Tela
        nome="fiscal-nfse-atividades"
        topo={
          <Topo
            titulo="Atividades de serviço"
            aoVoltar={() => void nav({ to: "/fiscal/nfse" })}
            acoes={s.podeCriar ? [{ rotulo: "Nova atividade de serviço", icone: Plus, aoTocar: () => s.abrir(), abre: "dialog" }] : undefined}
          />
        }
      >
        <ErroApoio consultas={[[s.config, OQUE.configNFSe]]} />
        <BuscaCelular rotulo="Nome, código ou CNAE" valor={s.q} aoMudar={s.setQ} />
        {s.podeCriar && (
          <div className="f15b-acoes">
            <Button type="button" className="cel-bt primary" onClick={() => s.abrir()} data-testid="nova-atividade">
              <Plus className="ic" />
              Nova atividade de serviço
            </Button>
          </div>
        )}
        {semRede ? (
          <EstadoSemConexao15B aoTentar={() => void s.lista.refetch()} />
        ) : (
          <ListaCelular
            consulta={s.lista}
            oque="as atividades de serviço"
            rotulo="Atividades de serviço"
            itens={s.itens}
            chave={(a) => a.id}
            vazio={<Empty title="Nenhuma atividade de serviço" text="Cadastre os serviços que a loja presta: o formulário da NFS-e preenche o código de tributação, o NBS, o CNAE e a alíquota do ISS." />}
            linha={renderLinha}
          />
        )}
      </Tela>
      {s.edit && (
        <FolhaEditarAtividade
          s={s}
          onExcluir={
            atual && s.editavel
              ? () => void s.excluir(atual).then((excluiu) => excluiu && s.fechar())
              : undefined
          }
        />
      )}
      {s.node}
    </div>
  );
}

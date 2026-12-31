// Descadastros e bloqueios no celular (CEL-16B): busca, pílulas com contagem por motivo, folha de bloqueio e folha de detalhe com liberação protegida.
import { DotsThreeVertical, Export, LockOpen, Plus, Prohibit } from "@phosphor-icons/react";
import { useRef } from "react";
import { fmtData } from "../../../lib/datas";
import { useEstadoDaTela } from "../../../lib/estado-da-tela";
import { SemConexao } from "../../../ui/celular/Estados";
import { Folha, FolhaDeAcoes, type AcaoDaFolha } from "../../../ui/celular/Folha";
import { Linha } from "../../../ui/celular/Linha";
import { BuscaCelular, ListaCelular } from "../../../ui/celular/ListaCelular";
import { Pilulas } from "../../../ui/celular/Pilulas";
import { Tela } from "../../../ui/celular/Tela";
import { Topo, type AcaoTopo } from "../../../ui/celular/Topo";
import { useFecharComPergunta } from "../../../ui/celular/useFecharComPergunta";
import { BotoesPagina } from "../../../ui/Paginacao";
import { Button, Empty, Field } from "../../../ui/ui";
import {
  ABAS_BLOQUEIO,
  mascararEmailBloqueio,
  podeLiberarBloqueio,
  rotuloMotivoBloqueio,
  useBloqueios,
  type BloqueioEmail,
} from "../bloqueios-regras";
import "./marketing-celular.css";

export default function BloqueiosCelular() {
  const st = useBloqueios({ protegido: true, confirmarLiberar: true });
  const [detalhe, setDetalhe] = useEstadoDaTela<BloqueioEmail | null>("mk-bloq:detalhe", null);
  const [bloquearAberto, setBloquearAberto] = useEstadoDaTela("mk-bloq:folha-nova", false);
  const [maisAberto, setMaisAberto] = useEstadoDaTela("mk-bloq:mais", false);

  const podeEditar = st.pode("marketing.bloqueios.editar");
  const itens = st.lista.data?.items ?? [];
  const detalheAtual = detalhe ? itens.find((x) => x.id === detalhe.id) ?? detalhe : null;

  const abrirBloquear = () => {
    st.novaAberturaBloquear();
    setBloquearAberto(true);
  };

  const fecharBloquear = () => {
    st.setEmails(""); // rascunho não sobrevive ao fechamento da folha
    st.novaAberturaBloquear();
    setBloquearAberto(false);
  };

  const acoesTopo: [AcaoTopo?, AcaoTopo?] = [
    podeEditar ? { rotulo: "Bloquear e-mails", icone: Plus, aoTocar: abrirBloquear, testid: "novo-bloqueio" } : undefined,
    { rotulo: "Mais ações", icone: DotsThreeVertical, aoTocar: () => setMaisAberto(true), abre: "dialog", testid: "bloqueios-mais" },
  ];

  const acoesMais: AcaoDaFolha[] = [
    {
      rotulo: st.exportando ? "Exportando…" : "Exportar CSV",
      icone: Export,
      aoTocar: () => void st.exportar(),
      desabilitada: !st.lista.data?.total || st.exportando,
      motivo: !st.lista.data?.total ? "Nenhum bloqueio para exportar" : undefined,
    },
  ];

  return (
    <div className="mk-cel">
      <Tela nome="mk-bloqueios" topo={<Topo titulo="Descadastros e bloqueios" acoes={acoesTopo} />}>
        <section className="cel-cartao mk-cel-cartao">
          <p className="mk-cel-texto">
            Endereços bloqueados são excluídos das promoções mesmo com consentimento ativo. Descadastro e spam exigem novo pedido do cliente.
          </p>
        </section>

        <BuscaCelular rotulo="Buscar e-mail ou cliente" valor={st.busca} aoMudar={st.mudarBusca} />

        <Pilulas
          rotulo="Filtrar por motivo"
          valor={st.motivo}
          aoEscolher={st.mudarMotivo}
          opcoes={ABAS_BLOQUEIO.map(([valor, rotulo]) => ({
            valor,
            rotulo,
            quantidade: st.lista.data ? st.lista.data.totais_por_motivo[valor || "todos"] ?? 0 : undefined,
          }))}
        />

        {st.semRede ? (
          <section className="cel-cartao mk-cel-cartao">
            <SemConexao detalhe="Conecte-se à internet para consultar os bloqueios de e-mail." />
            <Button type="button" className="cel-bt" onClick={() => void st.lista.refetch()}>
              Tentar novamente
            </Button>
          </section>
        ) : (
          <ListaCelular
            consulta={st.lista}
            oque="os bloqueios"
            rotulo="Descadastros e bloqueios"
            itens={itens}
            chave={(item) => item.id}
            vazio={
              <Empty
                icon={<Prohibit className="ic" />}
                title="Nenhum bloqueio encontrado."
                text={podeEditar ? "Para incluir, use «Bloquear e-mails», no alto da tela." : undefined}
              />
            }
            linha={(item) => {
              const partes = [item.cliente, item.promocao, fmtData(item.criado_em)].filter(Boolean);
              return (
                <Linha
                  titulo={mascararEmailBloqueio(item)}
                  secundaria={partes.join(" · ")}
                  situacao={{
                    texto: rotuloMotivoBloqueio(item.motivo),
                    tom: item.motivo === "spam" || item.motivo === "devolvido" ? "perigo" : item.motivo === "descadastro" ? "aviso" : "neutro",
                  }}
                  seta
                  abreDialogo
                  aoTocar={() => setDetalhe(item)}
                  testid="linha-bloqueio"
                />
              );
            }}
          />
        )}

        {st.lista.data && st.lista.data.total > st.lista.data.per_page && (
          <div className="mk-cel-paginacao">
            <BotoesPagina
              pagina={st.pagina}
              total={st.lista.data.total}
              tamanho={st.lista.data.per_page}
              paginar={st.setPagina}
              meio={<span>Página {st.pagina}</span>}
            />
          </div>
        )}
      </Tela>

      <FolhaDeAcoes aberta={maisAberto} onFechar={() => setMaisAberto(false)} acoes={acoesMais} />

      {bloquearAberto && (
        <BloquearEmailsFolha
          key={st.aberturaBloquear}
          texto={st.emails}
          setTexto={st.setEmails}
          ocupado={st.ocupado}
          bloquear={st.bloquear}
          fechar={fecharBloquear}
        />
      )}

      {detalheAtual && (
        <Folha
          aberta
          titulo={mascararEmailBloqueio(detalheAtual)}
          onFechar={() => setDetalhe(null)}
          testid="mk-detalhe-bloqueio"
          rodape={
            podeEditar && podeLiberarBloqueio(detalheAtual.motivo) ? (
              <Button
                type="button"
                className="cel-bt primary alto mk-cel-rodape-cheio"
                disabled={st.ocupado}
                carregando={st.ocupado}
                onClick={() => void st.liberar(detalheAtual, () => setDetalhe(null))}
              >
                <LockOpen className="ic" aria-hidden="true" />
                Liberar
              </Button>
            ) : undefined
          }
        >
          <dl className="mk-cel-dl">
            <div>
              <dt>E-mail</dt>
              <dd>{mascararEmailBloqueio(detalheAtual)}</dd>
            </div>
            <div>
              <dt>Cliente</dt>
              <dd>{detalheAtual.cliente || "—"}</dd>
            </div>
            <div>
              <dt>Motivo</dt>
              <dd>{rotuloMotivoBloqueio(detalheAtual.motivo)}</dd>
            </div>
            <div>
              <dt>Promoção</dt>
              <dd>{detalheAtual.promocao || "—"}</dd>
            </div>
            <div>
              <dt>Desde</dt>
              <dd>
                <time dateTime={detalheAtual.criado_em}>{fmtData(detalheAtual.criado_em)}</time>
              </dd>
            </div>
          </dl>
        </Folha>
      )}
      {st.confirmNode}
    </div>
  );
}

function BloquearEmailsFolha({
  texto,
  setTexto,
  ocupado,
  bloquear,
  fechar,
}: {
  texto: string;
  setTexto: (texto: string) => void;
  ocupado: boolean;
  bloquear: (texto: string, aoConcluir?: () => void) => Promise<void>;
  fechar: () => void;
}) {
  // O texto é o mesmo do computador (girar o aparelho não o apaga); fechar a folha o descarta.
  const saidaRef = useRef<(() => void) | null>(null);
  const pergunta = useFecharComPergunta(texto.trim().length > 0, fechar);
  saidaRef.current = pergunta.liberar;

  const enviar = async () => {
    if (!texto.trim()) return;
    await bloquear(texto, () => {
      saidaRef.current?.();
      fechar();
    });
  };

  return (
    <>
      <Folha
        aberta
        titulo="Bloquear e-mails"
        onFechar={pergunta.pedir}
        testid="mk-folha-bloquear"
        rodape={
          <Button
            type="button"
            className="cel-bt primary alto mk-cel-rodape-cheio"
            disabled={!texto.trim() || ocupado}
            carregando={ocupado}
            onClick={() => void enviar()}
          >
            Bloquear e-mails
          </Button>
        }
      >
        <span ref={pergunta.ref} hidden />
        <form
          className="mk-cel-form"
          onSubmit={(e) => {
            e.preventDefault();
            void enviar();
          }}
        >
          <Field label="E-mails a bloquear" req>
            <textarea value={texto} onChange={(e) => setTexto(e.target.value)} placeholder="Um e-mail por linha" required />
          </Field>
        </form>
      </Folha>
      {pergunta.node}
    </>
  );
}

import type { Schemas } from "@nitrous/api-client";
import { useRef, useState } from "react";
import { escopoDe, type Escopo } from "../../lib/offline/armazem";
import { avisarFalhaDaSubida } from "../../lib/offline/envio";
import type { ItemFila } from "../../lib/offline/fila";
import { useRede } from "../../lib/offline/rede";
import { useMe } from "../../lib/session";
import { useToast } from "../../ui/ui";
import { PessoaForm } from "../cadastros/PessoaForm";
import { dePessoa, type CadastroCliente, type ClienteCampo } from "./cliente";
import { corrigirClienteDaFila, enfileirarCliente, subirFilaDoCampo, type CorpoClienteFila } from "./fila-campo";

/**
 * Cadastro rápido: o passo a passo do cliente (E-01, com consulta de CNPJ e CEP) aberto por cima do pedido, sem trocar de rota.
 * Com sinal grava na hora e devolve o cliente novo. Sem sinal (VC-08) o mesmo passo a passo guarda o cadastro na fila de envio e
 * devolve um cliente provisório (id `tmp-…`, marcado como novo): o pedido já pode usá-lo, e o cadastro sobe antes do pedido.
 */
export const CadastroRapidoCliente: CadastroCliente = ({ aoCadastrar, aoFechar }) => {
  const { data: me } = useMe();
  const rede = useRede();
  const [semSinal] = useState(() => !rede.online); // quem abriu sem sinal segue sem sinal até salvar
  const provisorio = useRef<ClienteCampo | null>(null);
  if (!semSinal || !me) return <PessoaForm rota="clientes" embutido={{ aoSalvar: (p) => aoCadastrar(dePessoa(p)), aoFechar }} />;
  return (
    <PessoaForm
      rota="clientes"
      embutido={{
        aoFechar,
        aviso: "Cliente salvo: o cadastro é enviado quando houver conexão.",
        salvar: async (body) => {
          provisorio.current = await enfileirarCliente(escopoDe(me), body);
          return { ...body, id: provisorio.current.id } as Schemas["Pessoa"];
        },
        aoSalvar: () => provisorio.current && aoCadastrar(provisorio.current),
      }}
    />
  );
};

/** «Corrigir» o cadastro que o sistema recusou: o mesmo passo a passo, preenchido; ao salvar, o mesmo item volta à fila e tenta subir. */
export function CorrigirClienteDaFila({ e, item, onFechar }: { e: Escopo; item: ItemFila; onFechar: () => void }) {
  const toast = useToast();
  const { input } = item.corpo as CorpoClienteFila;
  // lista vazia não entra: o passo a passo precisa do endereço em branco que ele mesmo cria
  const [inicial] = useState(() => Object.fromEntries(Object.entries(input).filter(([, v]) => !(Array.isArray(v) && !v.length))));
  return (
    <PessoaForm
      rota="clientes"
      embutido={{
        inicial,
        aoFechar: onFechar,
        documentoRepetidoSegue: true, // o sistema responde «já existe» ao salvar e a fila oferece ligar os pedidos ao cadastro existente
        descartar: { titulo: "Sair sem corrigir?", texto: "As alterações serão perdidas. O cadastro permanece na fila, como foi recusado pelo sistema.", rotulo: "Sair" },
        aviso: "Cadastro corrigido: será enviado novamente.",
        salvar: async (body) => ({ ...body, id: (await corrigirClienteDaFila(e, item, body)).id }) as Schemas["Pessoa"],
        aoSalvar: () => {
          onFechar();
          void subirFilaDoCampo(e).catch((x) => avisarFalhaDaSubida(x, toast));
        },
      }}
    />
  );
}

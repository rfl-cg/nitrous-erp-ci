// A pessoa (cliente, fornecedor, transportadora…) vista pelo web: o endereço principal, o telefone de contato e a «parte» da nota.
// Um lugar só para a regra que 10 telas repetiam à mão. O detalhe da pessoa devolve os endereços na ordem de cadastro
// (`ordem`), e o principal pode não ser o primeiro; por isso a escolha é sempre: o marcado `principal`, senão o primeiro. Quando a regra mudar, muda aqui.

/** O endereço principal: o marcado `principal`, senão o primeiro; `undefined` se não há endereço. */
export const enderecoPrincipal = <E extends { principal?: boolean }>(es?: E[] | null): E | undefined => es?.find((e) => e.principal) ?? es?.[0];

/** O telefone de contato: o celular, senão o telefone fixo; vazio se nenhum dos dois foi informado. */
export const telefoneDe = (p: { celular?: string | null; telefone?: string | null }): string => p.celular || p.telefone || "";

/**
 * O campo chamado «Telefone» numa lista ou ficha: o telefone fixo, senão o celular (para o campo não ficar em branco).
 * **Não é o `telefoneDe`**: aquele é o contato (o celular primeiro, porque é por ele que chegam WhatsApp, aviso de entrega e cobrança).
 * Aqui a ordem é a contrária de propósito: a coluna «Celular» já mostra o `celular` sozinho ao lado, e trocar a ordem repetiria o número nas duas.
 * Vazio se nenhum dos dois foi informado; quem mostra põe o «—».
 */
export const telefoneExibido = (p: { telefone?: string | null; celular?: string | null }): string => p.telefone || p.celular || "";

type PessoaParte = {
  documento?: string | null;
  nome: string;
  razao_social?: string | null;
  im?: string | null;
  email?: string | null;
  celular?: string | null;
  telefone?: string | null;
};

type EnderecoParte = { cep?: string | null; logradouro?: string | null; numero?: string | null; complemento?: string | null; bairro?: string | null; cidade?: string | null; uf?: string | null };

/**
 * Os 12 campos que o destinatário da NF-e e o tomador da NFS-e têm em comum, tirados da pessoa e do endereço escolhido:
 * documento, nome (a razão social, senão o nome), IM, e-mail, telefone, CEP, logradouro, número, complemento, bairro, cidade e UF.
 * A nota espalha o resultado e acrescenta os campos só dela (`pessoa_id`, `ie`, `indicador_ie`…).
 */
export const dadosDaParte = (p: PessoaParte, e?: EnderecoParte) => ({
  documento: p.documento ?? "",
  nome: p.razao_social || p.nome,
  im: p.im ?? "",
  email: p.email ?? "",
  telefone: telefoneDe(p),
  cep: e?.cep ?? "",
  logradouro: e?.logradouro ?? "",
  numero: e?.numero ?? "",
  complemento: e?.complemento ?? "",
  bairro: e?.bairro ?? "",
  cidade: e?.cidade ?? "",
  uf: e?.uf ?? "",
});

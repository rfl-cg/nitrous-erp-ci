// A geometria dos campos da etiqueta (mm), fora da tela para o teste de node. As medidas geradas saem com 2 casas (ROB-154): sem
// isso, 33,9 × 0,22 aparecia como «7,457999999999999» no campo «Altura (mm)».
import { arred } from "@nitrous/numeros";
import type { Schemas } from "@nitrous/api-client";

type Campo = Schemas["CampoEtiqueta"];

/** Distribui os campos padrão numa etiqueta de largura × altura. */
export function camposPadrao(l: number, a: number): Campo[] {
  const m = 1.5;
  const largura = arred(l - 2 * m);
  return [
    { campo: "nome", x: m, y: m, largura, altura: arred(a * 0.22), fonte_pt: 7, negrito: true, alinhamento: "esquerda" },
    { campo: "valor", x: m, y: arred(m + a * 0.24), largura, altura: arred(a * 0.24), fonte_pt: 11, negrito: true, alinhamento: "direita" },
    { campo: "codigo_barras", x: m, y: arred(a * 0.52), largura, altura: arred(a * 0.46 - m), alinhamento: "centro" },
  ];
}

/** Encaixa os campos que já existem na etiqueta nova; sem nenhum, usa os padrão. */
export function ajustarCampos(campos: Campo[], l: number, a: number): Campo[] {
  if (!campos.length) return camposPadrao(l, a);
  return campos.map((k) => ({ ...k, largura: arred(Math.min(k.largura, l - k.x)), altura: arred(Math.min(k.altura, a - k.y)), x: arred(Math.min(k.x, l - 2)), y: arred(Math.min(k.y, a - 2)) }));
}

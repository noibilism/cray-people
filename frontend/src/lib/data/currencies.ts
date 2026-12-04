/**
 * ISO 4217 currencies in current use (code, English name, symbol where there is a common one).
 * Loaded on demand through `loadCurrencies()`; do not import this file from shared code that ships on first load.
 */
export interface Currency {
  /** ISO 4217 alpha-3, upper case. This is the value stored and sent to the API. */
  code: string;
  name: string;
  symbol?: string;
}

import { SUGGESTED_CURRENCY_CODES } from './currencies-meta';
export { SUGGESTED_CURRENCY_CODES };

// code|name|symbol (symbol optional)
const RAW = `AED|United Arab Emirates Dirham|د.إ;AFN|Afghan Afghani|؋;ALL|Albanian Lek|L;AMD|Armenian Dram|֏;ANG|Netherlands Antillean Guilder|ƒ;AOA|Angolan Kwanza|Kz;ARS|Argentine Peso|$;AUD|Australian Dollar|A$;AWG|Aruban Florin|ƒ;AZN|Azerbaijani Manat|₼;BAM|Bosnia and Herzegovina Convertible Mark|KM;BBD|Barbadian Dollar|$;BDT|Bangladeshi Taka|৳;BGN|Bulgarian Lev|лв;BHD|Bahraini Dinar|.د.ب;BIF|Burundian Franc|FBu;BMD|Bermudian Dollar|$;BND|Brunei Dollar|$;BOB|Bolivian Boliviano|Bs.;BRL|Brazilian Real|R$;BSD|Bahamian Dollar|$;BTN|Bhutanese Ngultrum|Nu.;BWP|Botswana Pula|P;BYN|Belarusian Ruble|Br;BZD|Belize Dollar|$;CAD|Canadian Dollar|CA$;CDF|Congolese Franc|FC;CHF|Swiss Franc|CHF;CLP|Chilean Peso|$;CNY|Chinese Yuan|¥;COP|Colombian Peso|$;CRC|Costa Rican Colon|₡;CUP|Cuban Peso|$;CVE|Cabo Verde Escudo|$;CZK|Czech Koruna|Kč;DJF|Djiboutian Franc|Fdj;DKK|Danish Krone|kr;DOP|Dominican Peso|RD$;DZD|Algerian Dinar|دج;EGP|Egyptian Pound|E£;ERN|Eritrean Nakfa|Nfk;ETB|Ethiopian Birr|Br;EUR|Euro|€;FJD|Fijian Dollar|$;FKP|Falkland Islands Pound|£;GBP|Pound Sterling|£;GEL|Georgian Lari|₾;GHS|Ghanaian Cedi|GH₵;GIP|Gibraltar Pound|£;GMD|Gambian Dalasi|D;GNF|Guinean Franc|FG;GTQ|Guatemalan Quetzal|Q;GYD|Guyanese Dollar|$;HKD|Hong Kong Dollar|HK$;HNL|Honduran Lempira|L;HTG|Haitian Gourde|G;HUF|Hungarian Forint|Ft;IDR|Indonesian Rupiah|Rp;ILS|Israeli New Shekel|₪;INR|Indian Rupee|₹;IQD|Iraqi Dinar|ع.د;IRR|Iranian Rial|﷼;ISK|Icelandic Krona|kr;JMD|Jamaican Dollar|J$;JOD|Jordanian Dinar|د.ا;JPY|Japanese Yen|¥;KES|Kenyan Shilling|KSh;KGS|Kyrgyzstani Som|с;KHR|Cambodian Riel|៛;KMF|Comorian Franc|CF;KPW|North Korean Won|₩;KRW|South Korean Won|₩;KWD|Kuwaiti Dinar|د.ك;KYD|Cayman Islands Dollar|$;KZT|Kazakhstani Tenge|₸;LAK|Lao Kip|₭;LBP|Lebanese Pound|ل.ل;LKR|Sri Lankan Rupee|Rs;LRD|Liberian Dollar|$;LSL|Lesotho Loti|L;LYD|Libyan Dinar|ل.د;MAD|Moroccan Dirham|د.م.;MDL|Moldovan Leu|L;MGA|Malagasy Ariary|Ar;MKD|Macedonian Denar|ден;MMK|Myanmar Kyat|K;MNT|Mongolian Tugrik|₮;MOP|Macanese Pataca|MOP$;MRU|Mauritanian Ouguiya|UM;MUR|Mauritian Rupee|₨;MVR|Maldivian Rufiyaa|Rf;MWK|Malawian Kwacha|MK;MXN|Mexican Peso|$;MYR|Malaysian Ringgit|RM;MZN|Mozambican Metical|MT;NAD|Namibian Dollar|$;NGN|Nigerian Naira|₦;NIO|Nicaraguan Cordoba|C$;NOK|Norwegian Krone|kr;NPR|Nepalese Rupee|₨;NZD|New Zealand Dollar|NZ$;OMR|Omani Rial|ر.ع.;PAB|Panamanian Balboa|B/.;PEN|Peruvian Sol|S/;PGK|Papua New Guinean Kina|K;PHP|Philippine Peso|₱;PKR|Pakistani Rupee|₨;PLN|Polish Zloty|zł;PYG|Paraguayan Guarani|₲;QAR|Qatari Riyal|ر.ق;RON|Romanian Leu|lei;RSD|Serbian Dinar|дин.;RUB|Russian Ruble|₽;RWF|Rwandan Franc|FRw;SAR|Saudi Riyal|ر.س;SBD|Solomon Islands Dollar|$;SCR|Seychellois Rupee|₨;SDG|Sudanese Pound|ج.س.;SEK|Swedish Krona|kr;SGD|Singapore Dollar|S$;SHP|Saint Helena Pound|£;SLE|Sierra Leonean Leone|Le;SOS|Somali Shilling|Sh;SRD|Surinamese Dollar|$;SSP|South Sudanese Pound|£;STN|Sao Tome and Principe Dobra|Db;SYP|Syrian Pound|£S;SZL|Swazi Lilangeni|E;THB|Thai Baht|฿;TJS|Tajikistani Somoni|SM;TMT|Turkmenistan Manat|m;TND|Tunisian Dinar|د.ت;TOP|Tongan Paanga|T$;TRY|Turkish Lira|₺;TTD|Trinidad and Tobago Dollar|TT$;TWD|New Taiwan Dollar|NT$;TZS|Tanzanian Shilling|TSh;UAH|Ukrainian Hryvnia|₴;UGX|Ugandan Shilling|USh;USD|United States Dollar|$;UYU|Uruguayan Peso|$U;UZS|Uzbekistani Som|soʻm;VES|Venezuelan Bolivar|Bs.S;VND|Vietnamese Dong|₫;VUV|Vanuatu Vatu|VT;WST|Samoan Tala|T;XAF|Central African CFA Franc|FCFA;XCD|East Caribbean Dollar|EC$;XOF|West African CFA Franc|CFA;XPF|CFP Franc|₣;YER|Yemeni Rial|﷼;ZAR|South African Rand|R;ZMW|Zambian Kwacha|ZK;ZWG|Zimbabwe Gold|ZiG`;

export const CURRENCY_LIST: readonly Currency[] = RAW.split(';').map((row) => {
  const [code = '', name = '', symbol] = row.split('|');
  return symbol ? { code, name, symbol } : { code, name };
});

/** Resolves the lazy chunk; used by `useCurrencies` and tests. */
export function loadCurrencies(): Promise<readonly Currency[]> {
  return Promise.resolve(CURRENCY_LIST);
}

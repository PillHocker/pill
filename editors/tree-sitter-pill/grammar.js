/**
 * @file Tree-sitter grammar for the Pill programming language (.pill)
 * @license MIT
 *
 * Mirrors the Pill-0 parser in bootstrap/parser.go.
 */

/// <reference types="tree-sitter-cli/dsl" />
// @ts-check

const PREC = {
  range: 1,
  or: 2,
  and: 3,
  bitor: 4,
  xor: 5,
  bitand: 6,
  equality: 7,
  compare: 8,
  shift: 9,
  additive: 10,
  multiplicative: 11,
  cast: 12,
  unary: 13,
  postfix: 14,
};

const PRIMITIVE_TYPES = [
  'i8', 'i16', 'i32', 'i64', 'isize',
  'u8', 'u16', 'u32', 'u64', 'usize',
  'f32', 'f64', 'bool', 'void',
];

/** comma separated list, optional trailing comma, may be empty */
function commaSep(rule) {
  return optional(commaSep1(rule));
}

/** comma separated list, optional trailing comma, at least one */
function commaSep1(rule) {
  return seq(rule, repeat(seq(',', rule)), optional(','));
}

/** list separated by `,` or `;`, optional trailing separator */
function memberList(rule) {
  const sep = choice(',', ';');
  return optional(seq(rule, repeat(seq(sep, rule)), optional(sep)));
}

module.exports = grammar({
  name: 'pill',

  word: $ => $.identifier,

  extras: $ => [/\s/, $.line_comment, $.block_comment],

  conflicts: $ => [
    // `ident {` may begin a struct literal or be followed by a block
    // (e.g. `while x { ... }`). GLR resolves it at the next token.
    [$._expression, $.struct_literal],
  ],

  rules: {
    source_file: $ => repeat($._item),

    _item: $ => choice(
      $.import_declaration,
      $.const_declaration,
      $.function_declaration,
      $.extern_function_declaration,
      $.struct_declaration,
      $.enum_declaration,
      $.trait_declaration,
      $.impl_declaration,
      ';',
    ),

    // ---------------------------------------------------------------- items

    const_declaration: $ => seq(
      optional($.visibility_modifier),
      'const',
      field('name', $.identifier),
      optional(seq(':', field('type', $._type))),
      '=',
      field('value', $._expression),
      optional(';'),
    ),

    import_declaration: $ => seq(
      'import',
      field('path', $.module_path),
      optional(choice(
        seq('as', field('alias', $.identifier)),
        $.import_list,
      )),
      optional(';'),
    ),

    import_list: $ => seq(
      '{',
      choice('*', commaSep($.import_item)),
      '}',
    ),

    import_item: $ => seq(
      field('name', $.identifier),
      optional(seq('as', field('alias', $.identifier))),
    ),

    module_path: $ => seq($.identifier, repeat(seq('.', $.identifier))),

    visibility_modifier: _ => 'pub',

    function_declaration: $ => seq(
      optional($.visibility_modifier),
      'fn',
      field('name', $.identifier),
      field('parameters', $.parameters),
      optional(seq('->', field('return_type', $._type))),
      field('body', $.block),
    ),

    extern_function_declaration: $ => seq(
      optional($.visibility_modifier),
      'extern',
      optional(field('abi', $.string_literal)),
      'fn',
      field('name', $.identifier),
      field('parameters', $.parameters),
      optional(seq('->', field('return_type', $._type))),
      optional(';'),
    ),

    parameters: $ => seq('(', commaSep($.parameter), ')'),

    impl_declaration: $ => seq(
      'impl',
      optional(field('type_parameters', $.type_parameters)),
      optional(seq(field('trait', $._type), 'for')),
      field('type', $._type),
      '{',
      repeat(choice($.function_declaration, ';')),
      '}',
    ),

    trait_declaration: $ => seq(
      optional($.visibility_modifier),
      'trait',
      field('name', alias($.identifier, $.type_identifier)),
      optional(seq(':', field('supertraits', $.trait_bounds))),
      '{',
      repeat(choice($.trait_method_declaration, $.function_declaration, ';')),
      '}',
    ),

    trait_method_declaration: $ => seq(
      optional($.visibility_modifier),
      'fn',
      field('name', $.identifier),
      field('parameters', $.parameters),
      optional(seq('->', field('return_type', $._type))),
      optional(';'),
    ),

    type_parameters: $ => seq('[', commaSep1($.type_parameter), ']'),

    type_parameter: $ => seq(
      field('name', $.identifier),
      optional(seq(':', field('bounds', $.trait_bounds))),
    ),

    trait_bounds: $ => seq($._type, repeat(seq('+', $._type))),

    derive_attribute: $ => seq(
      '@derive',
      '(',
      commaSep1($.identifier),
      ')',
    ),

    packed_attribute: _ => '@packed',

    soa_attribute: _ => '@soa',

    no_padding_attribute: _ => '@no_padding',

    page_attribute: $ => seq(
      '@page',
      '(',
      $.integer_literal,
      ')',
    ),

    align_attribute: $ => seq(
      '@align',
      '(',
      $.integer_literal,
      ')',
    ),

    parameter: $ => choice(
      seq(
        optional(field('mode', $.parameter_mode)),
        field('name', 'self'),
        optional(seq(':', optional(field('explicit_mode', $.parameter_mode)), field('type', $._type))),
      ),
      seq(
        field('name', $.identifier),
        ':',
        optional(field('mode', $.parameter_mode)),
        field('type', $._type),
      ),
    ),

    parameter_mode: _ => choice('let', 'inout', 'sink'),

    struct_declaration: $ => seq(
      repeat(choice(
        $.derive_attribute,
        $.packed_attribute,
        $.soa_attribute,
        $.no_padding_attribute,
        $.page_attribute,
        $.align_attribute,
      )),
      optional($.visibility_modifier),
      'struct',
      field('name', alias($.identifier, $.type_identifier)),
      optional(field('type_parameters', $.type_parameters)),
      field('body', $.field_declaration_list),
    ),

    field_declaration_list: $ => seq('{', memberList($.field_declaration), '}'),

    field_declaration: $ => seq(
      optional(choice($.visibility_modifier, 'priv')),
      field('name', alias($.identifier, $.field_identifier)),
      ':',
      field('type', $._type),
    ),

    enum_declaration: $ => seq(
      repeat($.derive_attribute),
      optional($.visibility_modifier),
      'enum',
      field('name', alias($.identifier, $.type_identifier)),
      optional(field('type_parameters', $.type_parameters)),
      field('body', $.enum_variant_list),
    ),

    enum_variant_list: $ => seq('{', memberList($.enum_variant), '}'),

    enum_variant: $ => seq(
      field('name', $.identifier),
      optional(seq('(', commaSep($.variant_field), ')')),
    ),

    variant_field: $ => seq(
      optional(seq(field('name', alias($.identifier, $.field_identifier)), ':')),
      field('type', $._type),
    ),

    // ---------------------------------------------------------------- types

    _type: $ => choice(
      $.primitive_type,
      $.function_type,
      $.generic_type,
      alias($.identifier, $.type_identifier),
      $.array_type,
      $.slice_type,
      $.pointer_type,
      seq('(', $._type, ')'),
    ),

    function_type: $ => seq(
      optional('own'),
      'fn',
      '(',
      commaSep($.function_type_parameter),
      ')',
      optional(seq('->', field('return_type', $._type))),
      optional($.effect_clause),
    ),

    function_type_parameter: $ => seq(
      optional(seq(field('name', $.identifier), ':')),
      optional(field('mode', $.parameter_mode)),
      field('type', $._type),
    ),

    effect_clause: $ => seq(
      '/',
      $.identifier,
      repeat(seq('+', $.identifier)),
    ),

    generic_type: $ => seq(
      field('name', alias($.identifier, $.type_identifier)),
      '[',
      commaSep1($._type),
      ']',
    ),

    primitive_type: _ => choice(...PRIMITIVE_TYPES),

    array_type: $ => seq('[', field('element', $._type), ';', field('length', $._expression), ']'),

    slice_type: $ => seq('[', field('element', $._type), ']'),

    pointer_type: $ => seq(
      '*',
      optional($.mutable_specifier),
      field('type', $._type),
    ),

    mutable_specifier: _ => 'mut',

    // ----------------------------------------------------------- statements

    block: $ => seq('{', repeat($._statement), '}'),

    _statement: $ => choice(
      ';',
      $.const_declaration,
      $.let_declaration,
      $.var_declaration,
      $.return_statement,
      $.defer_statement,
      $.break_statement,
      $.continue_statement,
      $.while_statement,
      $.for_statement,
      $.assignment_statement,
      $.expression_statement,
    ),

    let_declaration: $ => seq(
      optional($.align_attribute),
      'let',
      field('name', $.identifier),
      optional(seq(':', field('type', $._type))),
      '=',
      field('value', $._expression),
    ),

    var_declaration: $ => seq(
      optional($.align_attribute),
      'var',
      field('name', $.identifier),
      optional(seq(':', field('type', $._type))),
      '=',
      field('value', $._expression),
    ),

    return_statement: $ => prec.right(seq('return', optional($._expression))),

    defer_statement: $ => prec.right(seq('defer', choice($.block, $._statement))),

    break_statement: _ => 'break',

    continue_statement: _ => 'continue',

    while_statement: $ => seq(
      'while',
      field('condition', $._expression),
      field('body', $.block),
    ),

    for_statement: $ => seq(
      choice('for', 'plow'),
      field('pattern', $.identifier),
      'in',
      field('value', $._expression),
      field('body', $.block),
    ),

    assignment_statement: $ => seq(
      field('left', $._expression),
      field('operator', choice('=', '+=', '-=', '*=', '/=')),
      field('right', $._expression),
    ),

    expression_statement: $ => $._expression,

    // ---------------------------------------------------------- expressions

    _expression: $ => choice(
      $.identifier,
      $.primitive_type, // casts like `u8(x)`
      $.integer_literal,
      $.byte_literal,
      $.fstring_literal,
      $.string_literal,
      $.boolean_literal,
      $.builtin_identifier,
      $.parenthesized_expression,
      $.block,
      $.if_expression,
      $.match_expression,
      $.closure_expression,
      $.struct_literal,
      $.array_literal,
      $.call_expression,
      $.index_expression,
      $.field_expression,
      $.try_expression,
      $.unary_expression,
      $.cast_expression,
      $.binary_expression,
      $.range_expression,
    ),

    closure_expression: $ => prec.right(seq(
      optional('move'),
      '|',
      commaSep($.closure_parameter),
      '|',
      optional(seq('->', field('return_type', $._type))),
      optional($.effect_clause),
      field('body', choice($.block, $._expression)),
    )),

    closure_parameter: $ => seq(
      optional(field('mode', $.parameter_mode)),
      field('name', $.identifier),
      optional(seq(':', optional(field('explicit_mode', $.parameter_mode)), field('type', $._type))),
    ),

    parenthesized_expression: $ => seq('(', $._expression, ')'),

    call_expression: $ => prec(PREC.postfix, seq(
      field('function', $._expression),
      field('arguments', $.arguments),
    )),

    arguments: $ => seq('(', commaSep($._expression), ')'),

    index_expression: $ => prec(PREC.postfix, seq(
      field('value', $._expression),
      '[',
      field('index', $._expression),
      ']',
    )),

    field_expression: $ => prec(PREC.postfix, seq(
      field('value', $._expression),
      '.',
      field('field', alias($.identifier, $.field_identifier)),
    )),

    try_expression: $ => prec(PREC.postfix, seq($._expression, '?')),

    unary_expression: $ => prec(PREC.unary, seq(
      field('operator', choice('-', 'not', '*', '&', 'inout', 'sink')),
      field('operand', $._expression),
    )),

    cast_expression: $ => prec.left(PREC.cast, seq(
      field('value', $._expression),
      'as',
      field('type', $._type),
    )),

    binary_expression: $ => {
      const table = [
        [PREC.or, 'or'],
        [PREC.and, 'and'],
        [PREC.bitor, '|'],
        [PREC.xor, '^'],
        [PREC.bitand, '&'],
        [PREC.equality, choice('==', '!=')],
        [PREC.compare, choice('<', '<=', '>', '>=')],
        [PREC.shift, choice('<<', '>>')],
        [PREC.additive, choice('+', '-')],
        [PREC.multiplicative, choice('*', '/', '%')],
      ];
      return choice(...table.map(([p, op]) => prec.left(/** @type {number} */ (p), seq(
        field('left', $._expression),
        // @ts-ignore
        field('operator', op),
        field('right', $._expression),
      ))));
    },

    range_expression: $ => prec.left(PREC.range, seq(
      field('start', $._expression),
      choice('..', '..='),
      field('end', $._expression),
    )),

    if_expression: $ => prec.right(seq(
      'if',
      field('condition', $._expression),
      field('consequence', $.block),
      optional(seq(
        'else',
        field('alternative', choice($.block, $.if_expression)),
      )),
    )),

    match_expression: $ => seq(
      'match',
      field('value', $._expression),
      field('body', $.match_block),
    ),

    match_block: $ => seq('{', repeat($.match_arm), '}'),

    match_arm: $ => prec.right(seq(
      field('pattern', $._pattern),
      optional(seq('if', field('guard', $._expression))),
      '=>',
      field('value', $._expression),
      optional(','),
    )),

    _pattern: $ => choice(
      $.or_pattern,
      $._single_pattern,
    ),

    or_pattern: $ => prec.left(1, seq($._single_pattern, repeat1(seq('|', $._single_pattern)))),

    _single_pattern: $ => choice(
      $.range_pattern,
      $.integer_pattern,
      $.byte_literal,
      $.boolean_literal,
      $.wildcard_pattern,
      $.array_pattern,
      $.struct_pattern,
      $.variant_pattern,
    ),

    integer_pattern: $ => seq(optional('-'), $.integer_literal),

    range_pattern: $ => prec(2, seq(
      field('start', choice($.integer_pattern, $.byte_literal, $.identifier)),
      choice('..', '..='),
      field('end', choice($.integer_pattern, $.byte_literal, $.identifier)),
    )),

    array_pattern: $ => seq('[', commaSep($._pattern), ']'),

    struct_pattern: $ => seq(
      field('name', alias($.identifier, $.type_identifier)),
      '{',
      commaSep(choice('..', $.field_pattern)),
      '}',
    ),

    field_pattern: $ => seq(
      field('field', alias($.identifier, $.field_identifier)),
      optional(seq(':', field('pattern', $._pattern))),
    ),

    wildcard_pattern: _ => '_',

    variant_pattern: $ => seq(
      optional(seq(field('type', alias($.identifier, $.type_identifier)), '.')),
      field('name', $.identifier),
      optional(seq('(', commaSep($._pattern), ')')),
    ),

    array_literal: $ => seq(
      '[',
      optional(choice(
        seq(field('value', $._expression), ';', field('count', $._expression)),
        commaSep1($._expression),
      )),
      ']',
    ),

    struct_literal: $ => seq(
      field('name', alias($.identifier, $.type_identifier)),
      '{',
      commaSep1($.field_initializer),
      '}',
    ),

    field_initializer: $ => seq(
      field('field', alias($.identifier, $.field_identifier)),
      ':',
      field('value', $._expression),
    ),

    // -------------------------------------------------------------- tokens

    identifier: _ => /[A-Za-z_][A-Za-z0-9_]*/,

    builtin_identifier: _ => /@[A-Za-z_][A-Za-z0-9_]*/,

    integer_literal: _ => token(choice(
      /0[xX][0-9a-fA-F_]+/,
      /0[bB][01_]+/,
      /[0-9][0-9_]*/,
    )),

    byte_literal: _ => token(seq(
      'b\'',
      choice(/[^'\\]/, /\\x[0-9a-fA-F]{2}/, /\\[^x]/),
      '\'',
    )),

    fstring_literal: $ => seq(
      'f"',
      repeat(choice(
        $.fstring_escape_brace,
        $.fstring_interpolation,
        $.escape_sequence,
        token.immediate(prec(1, /[^"\\{}]+/)),
      )),
      token.immediate('"'),
    ),

    fstring_escape_brace: _ => choice('{{', '}}'),

    fstring_interpolation: $ => seq(
      token.immediate('{'),
      field('expression', $._expression),
      optional(seq(':', field('spec', token.immediate(/[xX]|\.[0-9]/)))),
      '}',
    ),

    string_literal: $ => seq(
      '"',
      repeat(choice($.string_content, $.escape_sequence)),
      token.immediate('"'),
    ),

    string_content: _ => token.immediate(prec(1, /[^"\\]+/)),

    escape_sequence: _ => token.immediate(seq(
      '\\',
      choice(/x[0-9a-fA-F]{2}/, /[^x]/),
    )),

    boolean_literal: _ => choice('true', 'false'),

    line_comment: _ => token(seq('//', /.*/)),

    block_comment: _ => token(seq(
      '/*',
      /[^*]*\*+([^/*][^*]*\*+)*/,
      '/',
    )),
  },
});

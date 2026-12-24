const assert = require('node:assert/strict');
const test = require('node:test');
const {forDisplay} = require('./docs-spec.cjs');

test('recursive resources become titled display nodes without mutating validation input', () => {
  const id = 'https://example.org/vm';
  const input = {$id: id, title: 'VM trace', type: 'object', properties: {sub: {anyOf: [{$ref: id}, {type: 'null'}]}}};
  const output = forDisplay(input);
  assert.equal(input.properties.sub.anyOf[0].$ref, id);
  assert.equal(output.properties.sub.anyOf[0].type, 'object');
  assert.equal(output.properties.sub.anyOf[0].title, 'VM trace');
  assert.match(output.properties.sub.anyOf[0].description, /Recursive reference to the "VM trace" schema/);
  assert.deepEqual(output.properties.sub.anyOf[1], {type: 'null'});
});
test('a reference to an unknown $id fails and fragment references are preserved', () => {
  assert.throws(() => forDisplay({$ref: 'https://example.org/missing'}), /No schema with \$id/);
  assert.deepEqual(forDisplay({$ref: '#/components/schemas/Value'}), {$ref: '#/components/schemas/Value'});
});
test('a branch that allows no members shows none of the shared ones', () => {
  const slots = {'^0x[0-9a-f]{64}$': {type: 'object'}};
  const schema = {
    type: 'object',
    properties: {storage: {type: 'object', patternProperties: slots}},
    oneOf: [{title: 'Deleted', properties: {storage: {maxProperties: 0}}}, {title: 'Kept'}],
  };
  const [deleted, kept] = forDisplay(schema).oneOf;
  assert.equal(deleted.properties.storage.patternProperties, undefined);
  assert.deepEqual(kept.properties.storage.patternProperties, slots);
});

const fs = require('node:fs');
const os = require('node:os');
const path = require('node:path');
const {execFileSync} = require('node:child_process');
const {documentForDisplay} = require('./docs-spec.cjs');

test('actual generated trace pages retain array, variant fields and localization', async () => {
  const {renderMethodsToMarkdown, identityEdits, identitySchemaEdits} = await import('@open-rpc/markdown-generator');
  const input = JSON.parse(fs.readFileSync(path.join(__dirname, '../openrpc.json')));
  const before = JSON.stringify(input);
  const display = documentForDisplay(input);
  display.methods = display.methods.filter(method => method.name.startsWith('trace_'));
  const pages = await renderMethodsToMarkdown(display, identitySchemaEdits, identityEdits);
  for (const page of pages) {
    assert.doesNotMatch(page.markdown, /`unknown(?: or|`)/);
    const method = input.methods.find(method => method.name === page.methodName);
    const parameters = page.markdown.split('## Parameters (by position)')[1].split('## Result')[0];
    for (const param of method.params) {
      const line = parameters.split('\n').find(line => line.startsWith(`**${param.name}** `));
      assert.ok(line, `${method.name} must render parameter ${param.name}`);
      assert.equal(line.includes('*required*'), Boolean(param.required), `${method.name}.${param.name} required status`);
    }
  }
  const many = pages.find(page => page.methodName === 'trace_callMany').markdown;
  assert.match(many, /\*\*Calls\*\* `array<\[object, array<string>\]>` \*required\*/);
  assert.match(many, /\*\*Position 0\*\* `object` \*required\*/);
  assert.match(many, /\*\*Position 1\*\* `array<string>` \*required\*/);
  assert.match(many, /`trace` `stateDiff` `vmTrace`/);
  assert.match(many, /\*\*Items\*\* `\[object, array<string>\]`[\s\S]*?`exactly 2 items`/);
  assert.doesNotMatch(many.split('**Items**')[0], /exactly 2 items/);
  assert.ok(many.indexOf('**Position 0**') < many.indexOf('**Position 1**'));
  assert.ok(many.indexOf('**Calls**') < many.indexOf('**Block**'));
  const example = input.methods.find(method => method.name === 'trace_callMany').examples[0];
  assert.ok(example.params[0].value.length > 0, 'render a nonempty Calls example');
  for (const entry of example.params[0].value) assert.equal(entry.length, 2);
  const block = pages.find(page => page.methodName === 'trace_block').markdown;
  assert.match(block, /\*\*Result\*\* `array<object>/);
  assert.match(block, /different variants may occur in the same array/);
  assert.doesNotMatch(block, /unknown or unknown/);
  for (const field of ['blockHash', 'blockNumber', 'transactionHash', 'transactionPosition', 'action', 'result', 'callType', 'init', 'gasUsed', 'output', 'code']) {
    assert.match(block, new RegExp(`\\*\\*${field}\\*\\* [^\\n]+\\*required\\*`));
  }
  assert.match(block, /Successful CALL/);
  assert.match(block, /Reverted CREATE/);
  assert.match(block, /Halted CREATE/);
  assert.match(block, /error must be absent/);
  assert.match(block, /result carries the frame's gas and revert bytes/);
  assert.match(block, /result is null/);
  assert.match(block, /\*\*creationMethod\*\* [^\n]+\*required\*/);
  assert.match(block, /\*\*transactionHash\*\* `null` \*required\*/);
  const get = pages.find(page => page.methodName === 'trace_get').markdown;
  assert.doesNotMatch(get, /TraceRewardAction/);
  const call = pages.find(page => page.methodName === 'trace_call').markdown;
  for (const method of ['trace_call', 'trace_callMany']) {
    const simulation = pages.find(page => page.methodName === method).markdown;
    assert.match(simulation, /known noncanonical block returns an error with code -32000 or -32001/);
    assert.match(simulation, /unknown block still requires -32001/);
  }
  assert.match(call, /Recursive reference to the "Recursive VM execution trace" schema/);
  // The block parameter may name a blockHash (EIP-1898); envelope frames carry no localization.
  assert.doesNotMatch(call.split('## Result')[1], /\*\*blockHash\*\*/);
  for (const field of ['chainId', 'authorizationList', 'blobVersionedHashes', 'maxFeePerBlobGas']) {
    assert.ok(call.includes(`**${field}**`), `standard call field ${field} must be visible`);
  }
  assert.match(call, /Only fields outside this schema are ignored/);
  for (const param of ['StateOverrides', 'BlockOverrides']) assert.ok(call.includes(`**${param}**`), `reserved ${param} parameter must be visible`);
  const filter = pages.find(page => page.methodName === 'trace_filter').markdown;
  for (const field of ['blockHash', 'fromAddress', 'toAddress']) {
    assert.ok(filter.includes(`**${field}**`), `nullable filter field ${field} must be visible`);
  }
  assert.match(filter, /Missing, null or empty/);
  assert.match(filter, /-32602/);
  assert.match(filter, /-32001/);
  assert.match(filter, /callers may omit it and clients implement it/);
  assert.match(filter, /The block must be canonical and executed/);
  assert.doesNotMatch(filter, /orphan/);
  assert.match(get, /Integer path entries are rejected as invalid parameters \(-32602 recommended\)/);

  assert.equal(JSON.stringify(input), before);
});

test('the projected document keeps no recursive $ref, which the docs build would fetch', () => {
  const display = documentForDisplay(JSON.parse(fs.readFileSync(path.join(__dirname, '../openrpc.json'))));
  const refs = [];
  const walk = value => {
    if (Array.isArray(value)) value.forEach(walk);
    else if (value !== null && typeof value === 'object') {
      if (typeof value.$ref === 'string' && !value.$ref.startsWith('#')) refs.push(value.$ref);
      Object.values(value).forEach(walk);
    }
  };
  display.methods.forEach(method => walk([method.params, method.result, method.errors]));
  assert.deepEqual(refs, []);
  assert.ok(display.methods.some(method => method.name === 'debug_traceCall'));
});

test('projection preserves examples as data', () => {
  const example = {oneOf: [{$ref: 'https://example.org/missing'}], type: 'array', items: {const: 'value'}};
  const doc = {methods: [{params: [], result: {schema: {type: 'object'}}, examples: [example]}]};
  assert.deepEqual(documentForDisplay(doc).methods[0].examples, [example]);
});

test('watched rebuild refreshes the projection; startup/release hooks preserve prepared specs', () => {
  const dir = fs.mkdtempSync(path.join(os.tmpdir(), 'docs-refresh-'));
  try {
    const pkg = JSON.parse(fs.readFileSync(path.join(__dirname, '../package.json')));
    assert.match(pkg.scripts.watch, /--exec "npm run docs:refresh"/);
    // Substitute only the expensive Go build with a deterministic source copy.
    // Run the real npm command chain, projection and copy in a scratch site.
    pkg.scripts['build:spec'] = 'node build.cjs';
    fs.mkdirSync(path.join(dir, 'scripts'));
    fs.mkdirSync(path.join(dir, 'docs-api/docs'), {recursive: true});
    fs.writeFileSync(path.join(dir, 'package.json'), JSON.stringify(pkg));
    fs.copyFileSync(path.join(__dirname, 'docs-spec.cjs'), path.join(dir, 'scripts/docs-spec.cjs'));
    fs.writeFileSync(path.join(dir, 'README.md'), 'Watch test');
    fs.writeFileSync(path.join(dir, 'build.cjs'), "require('fs').copyFileSync('source.json','openrpc.json')");
    const run = script => execFileSync('npm', ['run', script], {cwd: dir, stdio: 'pipe'});
    for (const description of ['before edit', 'after edit']) {
      fs.writeFileSync(path.join(dir, 'source.json'), JSON.stringify({methods: [{params: [], result: {schema: {type: 'string', description}}}]}));
      run('docs:refresh');
      const projected = JSON.parse(fs.readFileSync(path.join(dir, 'docs-openrpc.json')));
      assert.equal(projected.methods[0].result.schema.description, description);
    }
    assert.equal(fs.readFileSync(path.join(dir, 'docs-api/docs/quickstart.md'), 'utf8'), 'Watch test');
    // A prepared release must not be rebuilt by either lifecycle hook.
    fs.writeFileSync(path.join(dir, 'build.cjs'), 'process.exit(99)');
    for (const hook of ['prestart', 'prebuild:docusaurus']) {
      fs.rmSync(path.join(dir, 'docs-openrpc.json'));
      run(hook);
      assert.ok(fs.existsSync(path.join(dir, 'docs-openrpc.json')));
    }
  } finally { fs.rmSync(dir, {recursive: true, force: true}); }
});

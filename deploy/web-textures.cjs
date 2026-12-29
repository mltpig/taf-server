// Run against the exported web-mobile directory. The PNG files remain
// available for clients without WebP support and for lossless rollback.
const fs = require('node:fs')
const path = require('node:path')
const sharp = require('sharp')
const root = path.join(process.argv[2], 'assets/resources/native')
const jobs = fs.readdirSync(root, {recursive: true})
    .filter(file => file.endsWith('.png')).map(file => path.join(root, file))
    .filter(file => fs.statSync(file).size > 100 * 1024)
let before = 0, after = 0, count = 0
async function worker() {
    while (jobs.length) {
        const file = jobs.pop(), size = fs.statSync(file).size
        const output = file + '.webp'
        const input = sharp(file)
        const meta = await input.metadata()
        const encoded = await input.webp({quality: 84, alphaQuality: 100, effort: 4, smartSubsample: true}).toBuffer()
        const result = await sharp(encoded).metadata()
        if (result.width !== meta.width || result.height !== meta.height || (meta.hasAlpha && !result.hasAlpha && !(await sharp(file).stats()).isOpaque)) {
            throw new Error('Unexpected texture format ' + file)
        }
        if (encoded.length >= size) {
            fs.rmSync(output, {force: true})
            continue
        }
        fs.writeFileSync(output, encoded)
        count++
        before += size
        after += encoded.length
    }
}
Promise.all([worker(),worker(),worker()]).then(() => console.log({count,before,after})).catch(err => {
    console.error(err)
    process.exitCode = 1
})

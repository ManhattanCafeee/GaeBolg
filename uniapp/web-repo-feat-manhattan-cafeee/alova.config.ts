import { defineConfig } from '@alova/wormhole'
import { defaultsPlugin, toPlugin } from '../../frontend/packages/nuxt-modules/alova/lib/plugin'

const outputDir = 'src/api/generated'

export default defineConfig({
  generator: [
    {
      input: '../../backend/docs/swagger.json',
      plugins: [
        defaultsPlugin(outputDir, {
          filter: (name: string) => name !== 'Fail' && name !== 'Response',
          fileFieldNames: ['file', 'image'],
        }),
        toPlugin(outputDir, {
          filter: (name: string) => name !== 'Fail' && name !== 'Response',
          pk: [
            { pk: 'id', suffix: '_id', excludes: ['object_id'] },
            { pk: 'id', suffix: '_ids', isArray: true },
          ],
        }),
      ],
      platform: 'swagger',
      output: outputDir,
      type: 'ts',
    },
  ],
})

<template>
  <div class="w-full flex-1 flex flex-col gap-4 sm:gap-6">
    <!-- 页头与操作区 -->
    <div
      class="sticky -top-[14px] sm:-top-6 z-20 -mt-3.5 sm:-mt-4 pt-5 sm:pt-7 pb-2 sm:pb-2.5 bg-[#f5f7fa]/90 dark:bg-[#12141a]/90 backdrop-blur-md flex items-center justify-between gap-3 w-full transition-all duration-200">
      <h1 class="text-xl font-bold text-slate-800 dark:text-slate-100 tracking-tight">应用设置</h1>

      <!-- 右侧同行操作按钮组 -->
      <div v-auto-animate class="flex items-center gap-2 shrink-0">
        <n-button v-if="isChanged" size="small" :disabled="saving" @click="handleReset"
          class="!h-8 !px-3 rounded-lg text-xs font-medium transition-transform duration-150 active:scale-95">
          <template #icon>
            <n-icon :size="15">
              <X />
            </n-icon>
          </template>
          取消
        </n-button>

        <n-button type="primary" size="small" :loading="saving" :disabled="!isChanged || loadError || !configLoaded"
          @click="handleSave"
          class="!h-8 !px-3 rounded-lg text-xs font-medium shadow-xs shadow-fnos-blue/20 transition-all duration-150 active:scale-95 shrink-0">
          保存设置
        </n-button>
      </div>
    </div>

    <!-- 加载状态与表单内容过渡容器 -->
    <div v-auto-animate class="w-full flex-1">
      <!-- 加载失败轻量状态 -->
      <n-card v-if="loadError && !configLoaded" :bordered="false" class="shadow-sm py-12 text-center rounded-2xl">
        <n-empty description="配置加载失败">
          <template #extra>
            <n-button size="small" secondary @click="configStore.fetchConfig(true)"
              class="transition-transform duration-150 active:scale-95">
              重新加载
            </n-button>
          </template>
        </n-empty>
      </n-card>

      <!-- 配置表单内容 -->
      <n-form v-else ref="formRef" :model="config" :rules="rules" label-placement="top" size="medium">
        <div class="flex flex-col gap-4 sm:gap-6">
          <!-- 核心服务网络与端口配置卡片 -->
          <n-card title="核心服务" :bordered="false" class="shadow-sm rounded-2xl">
            <n-grid :cols="2" :x-gap="20" :y-gap="16" responsive="screen" item-responsive>
              <!-- 第一行：内部端口 反代端口 -->
              <n-gi span="2 m:1">
                <n-form-item label="内部监听端口" path="server_port">
                  <template #label>
                    <div class="flex items-center gap-1.5">
                      <span>内部监听端口</span>
                      <n-tooltip :trigger="isTouch ? 'click' : 'hover'">
                        <template #trigger>
                          <n-icon size="14"
                            class="text-slate-400 dark:text-slate-500 cursor-help transition-colors active:text-fnos-blue dark:active:text-blue-400">
                            <Help />
                          </n-icon>
                        </template>
                        DeepSeek Harness 本地后端进程监听端口，默认 2298
                      </n-tooltip>
                    </div>
                  </template>
                  <n-input-number v-model:value="config.server_port" :min="1" :max="65535" placeholder="2298"
                    class="w-full" />
                </n-form-item>
              </n-gi>

              <n-gi span="2 m:1">
                <n-form-item label="反向代理端口" path="proxy_port">
                  <template #label>
                    <div class="flex items-center gap-1.5">
                      <span>反向代理端口</span>
                      <n-tooltip :trigger="isTouch ? 'click' : 'hover'">
                        <template #trigger>
                          <n-icon size="14"
                            class="text-slate-400 dark:text-slate-500 cursor-help transition-colors active:text-fnos-blue dark:active:text-blue-400">
                            <Help />
                          </n-icon>
                        </template>
                        对外暴露的反向代理端口（默认 2299），仅在「网关+端口」或「自定义」模式下启用监听
                      </n-tooltip>
                    </div>
                  </template>
                  <n-input-number v-model:value="config.proxy_port" :min="1" :max="65535" placeholder="2299"
                    :disabled="config.access_mode === 'fngateway'" class="w-full" />
                </n-form-item>
              </n-gi>

              <!-- 第二行：堆内存上限 反代密码 -->
              <n-gi span="2 m:1">
                <n-form-item label="堆内存上限" path="heap_memory_limit">
                  <template #label>
                    <div class="flex items-center gap-1.5">
                      <span>堆内存上限 (Heap Memory)</span>
                      <n-tooltip :trigger="isTouch ? 'click' : 'hover'">
                        <template #trigger>
                          <n-icon size="14"
                            class="text-slate-400 dark:text-slate-500 cursor-help transition-colors active:text-fnos-blue dark:active:text-blue-400">
                            <Help />
                          </n-icon>
                        </template>
                        Node.js 核心服务最大堆内存限制 (--max-old-space-size)，若分析超大项目发生内存溢出时可调高。
                      </n-tooltip>
                    </div>
                  </template>
                  <n-select v-model:value="config.heap_memory_limit" :options="heapMemoryOptions"
                    placeholder="自动 (系统默认)" />
                </n-form-item>
              </n-gi>

              <n-gi span="2 m:1">
                <n-form-item label="反代访问密码" path="access_password">
                  <template #label>
                    <div class="flex items-center gap-1.5">
                      <span>反代访问密码</span>
                      <n-tooltip :trigger="isTouch ? 'click' : 'hover'">
                        <template #trigger>
                          <n-icon size="14"
                            class="text-slate-400 dark:text-slate-500 cursor-help transition-colors active:text-fnos-blue dark:active:text-blue-400">
                            <Help />
                          </n-icon>
                        </template>
                        反向代理端口的访问密码；「网关+端口」模式下必填，「自定义」模式下留空将依赖外部反代鉴权
                      </n-tooltip>
                    </div>
                  </template>
                  <n-input type="password" show-password-on="click" v-model:value="config.access_password"
                    :disabled="config.access_mode === 'fngateway'" :placeholder="accessPasswordPlaceholder"
                    autocomplete="new-password" />
                </n-form-item>
              </n-gi>

              <!-- 第三行：访问方式 -->
              <n-gi span="2">
                <n-form-item label="访问方式" path="access_mode" :show-feedback="false">
                  <template #label>
                    <div class="flex items-center gap-1.5">
                      <span>访问方式</span>
                      <n-tooltip :trigger="isTouch ? 'click' : 'hover'">
                        <template #trigger>
                          <n-icon size="14"
                            class="text-slate-400 dark:text-slate-500 cursor-help transition-colors active:text-fnos-blue dark:active:text-blue-400">
                            <Help />
                          </n-icon>
                        </template>
                        控制内置反代端口的启用状态及概览页「进入 Harness」按钮的打开方式
                      </n-tooltip>
                    </div>
                  </template>
                  <n-radio-group v-model:value="config.access_mode" size="medium" class="w-full flex">
                    <n-radio-button value="fngateway" class="!flex-1 text-center">
                      飞牛网关
                    </n-radio-button>
                    <n-radio-button value="port" class="!flex-1 text-center">
                      网关+端口
                    </n-radio-button>
                    <n-radio-button value="custom" class="!flex-1 text-center">
                      自定义
                    </n-radio-button>
                  </n-radio-group>
                </n-form-item>
                <div v-if="config.access_mode === 'fngateway'"
                  class="mt-2 text-xs text-slate-500 dark:text-slate-400 leading-relaxed">
                  仅通过飞牛统一网关访问，不开放内置反代端口。
                </div>
                <div v-else-if="config.access_mode === 'port'"
                  class="mt-2 text-xs text-slate-500 dark:text-slate-400 leading-relaxed">
                  同时开放内置反代端口（须设密码），概览页入口仍走飞牛网关。
                </div>
                <div v-else-if="config.access_mode === 'custom'"
                  class="mt-2 text-xs text-slate-500 dark:text-slate-400 leading-relaxed">
                  同时开放内置反代端口（密码可留空），概览页入口跳转下方自定义地址。
                </div>
              </n-gi>

              <!-- 自定义外部地址输入框 (仅在选中自定义模式时动态渲染) -->
              <n-gi v-if="config.access_mode === 'custom'" span="2">
                <n-form-item label="自定义外部访问地址" path="reverse_proxy_url">
                  <template #label>
                    <div class="flex items-center gap-1.5">
                      <span>自定义外部访问地址</span>
                      <n-tooltip :trigger="isTouch ? 'click' : 'hover'">
                        <template #trigger>
                          <n-icon size="14"
                            class="text-slate-400 dark:text-slate-500 cursor-help transition-colors active:text-fnos-blue dark:active:text-blue-400">
                            <Help />
                          </n-icon>
                        </template>
                        点击概览页「进入 Harness」时跳转的绝对 URL (例如 https://dsh.nas.com:2299)
                      </n-tooltip>
                    </div>
                  </template>
                  <n-input v-model:value="config.reverse_proxy_url" placeholder="例如 https://dsh.example.com:2299"
                    clearable />
                </n-form-item>
                <n-alert v-if="!config.access_password?.trim()" type="warning" :bordered="false"
                  class="mt-1 rounded-xl text-xs">
                  当前未设置反代访问密码，内置反代端口（{{ config.proxy_port || 2299 }}）将以无鉴权模式监听。请确保外部反向代理已配置独立访问控制，避免将端口直接暴露至公网。
                </n-alert>
              </n-gi>

            </n-grid>
          </n-card>

          <!-- 网络与依赖源卡片 -->
          <n-card title="网络与依赖源" :bordered="false" class="shadow-sm rounded-2xl">
            <div class="space-y-4">
              <n-form-item path="update_channel">
                <template #label>
                  <div class="flex items-center gap-1.5">
                    <span>DSH 版本更新通道</span>
                    <n-tooltip :trigger="isTouch ? 'click' : 'hover'">
                      <template #trigger>
                        <n-icon size="14"
                          class="text-slate-400 dark:text-slate-500 cursor-help transition-colors active:text-fnos-blue dark:active:text-blue-400">
                          <Help />
                        </n-icon>
                      </template>
                      latest、alpha、next 直接对应 DSH npm 包的 dist-tag；newest 取全量已发布版本中的最高版本
                    </n-tooltip>
                  </div>
                </template>
                <n-select v-model:value="config.update_channel" :options="updateChannelOptions" />
              </n-form-item>

              <n-form-item path="npm_registry">
                <template #label>
                  <div class="flex items-center gap-1.5">
                    <span>NPM 依赖源</span>
                    <n-tooltip :trigger="isTouch ? 'click' : 'hover'">
                      <template #trigger>
                        <n-icon size="14"
                          class="text-slate-400 dark:text-slate-500 cursor-help transition-colors active:text-fnos-blue dark:active:text-blue-400">
                          <Help />
                        </n-icon>
                      </template>
                      用于插件安装与环境更新时的 npm/pnpm 依赖包下载
                    </n-tooltip>
                  </div>
                </template>
                <n-select v-model:value="config.npm_registry" :options="npmRegistryOptions" />
              </n-form-item>

              <n-form-item path="network_proxy">
                <template #label>
                  <div class="flex items-center gap-1.5">
                    <span>网络代理地址 (HTTP / SOCKS5)</span>
                    <n-tooltip :trigger="isTouch ? 'click' : 'hover'">
                      <template #trigger>
                        <n-icon size="14"
                          class="text-slate-400 dark:text-slate-500 cursor-help transition-colors active:text-fnos-blue dark:active:text-blue-400">
                          <Help />
                        </n-icon>
                      </template>
                      用于 NPM 依赖下载与版本检测，留空使用系统直连
                    </n-tooltip>
                  </div>
                </template>
                <n-input v-model:value="config.network_proxy"
                  placeholder="例如 http://192.168.1.100:7890 或 socks5://192.168.1.100:7890" clearable />
              </n-form-item>

              <div class="pt-3 border-t border-slate-100 dark:border-slate-800/80 space-y-1.5">
                <div class="flex items-center justify-between gap-3">
                  <div class="flex items-center gap-1.5">
                    <span class="text-sm font-medium text-slate-800 dark:text-slate-100">应用于 DSH 服务进程</span>
                    <n-tooltip :trigger="isTouch ? 'click' : 'hover'">
                      <template #trigger>
                        <n-icon size="14"
                          class="text-slate-400 dark:text-slate-500 cursor-help transition-colors active:text-fnos-blue dark:active:text-blue-400">
                          <Help />
                        </n-icon>
                      </template>
                      启用后向 Node.js 进程注入 HTTP_PROXY / HTTPS_PROXY 并设置 NODE_USE_ENV_PROXY=1
                    </n-tooltip>
                  </div>
                  <n-switch v-model:value="config.proxy_dsh_runtime" :disabled="!config.network_proxy?.trim()"
                    size="medium" class="shrink-0" />
                </div>
                <div class="text-xs text-slate-500 dark:text-slate-400 leading-relaxed">
                  启用后让 DSH 使用网络代理访问外部网络。
                </div>
              </div>
            </div>
          </n-card>

          <!-- 重置修复卡片 -->
          <n-card title="重置修复" :bordered="false"
            class="shadow-sm rounded-2xl border border-rose-100 dark:border-rose-950/40">
            <div class="space-y-2">
              <div class="flex items-center justify-between gap-3">
                <div class="text-sm font-medium text-slate-800 dark:text-slate-100">
                  保留数据并干净部署当前版本
                </div>
                <n-button type="error" size="small" secondary :loading="isBuilding"
                  :disabled="isActionLocked" @click="handleRepairCurrent"
                  class="shrink-0 !h-8 !px-3.5 rounded-xl font-medium transition-transform duration-150 active:scale-95">
                  重置
                </n-button>
              </div>
              <div class="text-xs text-slate-500 dark:text-slate-400 leading-relaxed">
                适用于插件冲突、服务崩溃或运行环境损坏等场景。保留模型 API 密钥、历史会话记录与系统设置，清空运行环境并在线重装当前 DSH 版本。
              </div>
            </div>
          </n-card>
        </div>
      </n-form>
    </div>
  </div>
</template>

<script setup lang="ts">
import { ref, computed, h, watch, onMounted, onUnmounted } from 'vue'
import { storeToRefs } from 'pinia'
import {
  NCard,
  NAlert,
  NForm,
  NFormItem,
  NGrid,
  NGi,
  NInput,
  NInputNumber,
  NSelect,
  NRadioGroup,
  NRadioButton,
  NEmpty,
  NTooltip,
  NIcon,
  NButton,
  NSwitch,
  NModal,
  useMessage,
  useDialog,
  type FormInst,
  type FormRules
} from 'naive-ui'
import {
  Help,
  X,
  ExternalLink
} from '@vicons/tabler'
import { useConfigStore } from '../stores/config'
import { useSystemStore } from '../stores/system'
import { trimSdk } from '../utils/trimSdk'
import { useIsTouchDevice } from '../utils/device'

const configStore = useConfigStore()
const systemStore = useSystemStore()
const { isBuilding, isActionLocked, isRunning } = storeToRefs(systemStore)
const message = useMessage()
const dialog = useDialog()
const isTouch = useIsTouchDevice()

const formRef = ref<FormInst | null>(null)

const {
  config,
  savedConfig,
  saving,
  loadError,
  configLoaded,
  isChanged,
  isServerPortChanged,
  isHeapMemoryChanged,
  isProxyDshChanged
} = storeToRefs(configStore)

// 堆内存上限选项
const heapMemoryOptions = [
  { label: '自动 (系统默认)', value: 0 },
  { label: '2 GB', value: 2 },
  { label: '4 GB', value: 4 },
  { label: '6 GB', value: 6 },
  { label: '8 GB', value: 8 },
  { label: '10 GB', value: 10 }
]

// NPM 依赖源选项
const npmRegistryOptions = [
  { label: '淘宝镜像源 (npmmirror.com)', value: 'https://registry.npmmirror.com' },
  { label: '腾讯云镜像源 (cloud.tencent.com)', value: 'https://mirrors.cloud.tencent.com/npm/' },
  { label: '华为云镜像源 (huaweicloud.com)', value: 'https://repo.huaweicloud.com/repository/npm/' },
  { label: 'npm 官方源 (npmjs.org)', value: 'https://registry.npmjs.org' }
]

// 版本更新通道选项
const updateChannelOptions = [
  { label: 'latest', value: 'latest' },
  { label: 'alpha', value: 'alpha' },
  { label: 'next', value: 'next' },
  { label: 'newest', value: 'newest' }
]

watch(isChanged, (changed) => {
  if (changed) {
    trimSdk.setExitPageTips({
      title: '设置未保存',
      content: '当前设置有未保存的修改，离开可能丢失这些内容。'
    })
  } else {
    trimSdk.clearExitPageTips()
  }
}, { immediate: true })

onUnmounted(() => {
  trimSdk.clearExitPageTips()
})

// 反代访问密码输入框占位文案
const accessPasswordPlaceholder = computed(() => {
  if (config.value.access_mode === 'port') return '必填，用于保护反代端口访问'
  if (config.value.access_mode === 'custom') return '建议设置，留空则依赖外部反代鉴权'
  return '飞牛网关模式不启用反代端口'
})

watch(
  () => config.value.access_mode,
  () => {
    formRef.value?.restoreValidation()
  }
)

// 表单输入校验规则
const rules = computed<FormRules>(() => ({
  server_port: [
    { required: true, type: 'number', message: '请输入内部监听端口', trigger: ['input', 'blur'] },
    {
      validator(_rule, value: number) {
        if (!value || value < 1 || value > 65535) {
          return new Error('端口范围必须在 1 ~ 65535 之间')
        }
        if (value === config.value.proxy_port) {
          return new Error('内部监听端口不能与反向代理端口相同')
        }
        return true
      },
      trigger: ['input', 'blur']
    }
  ],
  proxy_port: [
    {
      required: config.value.access_mode !== 'fngateway',
      type: 'number',
      message: '请输入反向代理端口',
      trigger: ['input', 'blur']
    },
    {
      validator(_rule, value: number) {
        if (!value || value < 1 || value > 65535) {
          return new Error('端口范围必须在 1 ~ 65535 之间')
        }
        if (value === config.value.server_port) {
          return new Error('反向代理端口不能与内部监听端口相同')
        }
        return true
      },
      trigger: ['input', 'blur']
    }
  ],
  access_password: [
    {
      required: config.value.access_mode === 'port',
      validator(_rule, value: string) {
        if (config.value.access_mode === 'port' && (!value || !value.trim())) {
          return new Error('网关+端口模式下必须设置反代访问密码')
        }
        return true
      },
      trigger: ['input', 'blur']
    }
  ],
  network_proxy: [
    {
      validator(_rule, value: string) {
        if (!value || !value.trim()) return true
        const trimmed = value.trim()
        if (!/^(http|https|socks5|socks5h):\/\//i.test(trimmed)) {
          return new Error('代理地址需以 http://、https:// 或 socks5:// 开头')
        }
        return true
      },
      trigger: ['input', 'blur']
    }
  ],
  reverse_proxy_url: [
    {
      validator(_rule, value: string) {
        if (config.value.access_mode !== 'custom') return true
        if (!value || !value.trim()) {
          return new Error('自定义模式下必须填写外部访问地址')
        }
        const trimmed = value.trim()
        if (!/^(http|https):\/\//i.test(trimmed)) {
          return new Error('外部访问地址需以 http:// 或 https:// 开头')
        }
        return true
      },
      trigger: ['input', 'blur']
    }
  ]
}))

onMounted(async () => {
  const hasValidUpdateChannel = updateChannelOptions.some((option) => option.value === config.value.update_channel)
  if (!configLoaded.value || !hasValidUpdateChannel) {
    await configStore.fetchConfig(true)
    if (loadError.value) {
      message.error('加载配置失败')
    }
  }
})

// 执行实际保存
async function executeSave() {
  const res = await configStore.saveConfig()
  if (res.success) {
    message.success(res.message || '设置保存成功')
  } else {
    message.error(res.message || '保存设置失败')
  }
}

// 提交保存
async function handleSave() {
  if (!formRef.value) return
  try {
    await formRef.value.validate()
  } catch {
    message.error('请检查表单填写是否正确')
    return
  }

  // 端口、内存或 DSH 运行时代理变更时提示重启
  if ((isServerPortChanged.value || isHeapMemoryChanged.value || isProxyDshChanged.value) && isRunning.value) {
    const changes: string[] = []
    if (isServerPortChanged.value) {
      changes.push(`内部监听端口已由 ${savedConfig.value?.server_port || 2298} 变更为 ${config.value.server_port}`)
    }
    if (isHeapMemoryChanged.value) {
      const oldMem = savedConfig.value?.heap_memory_limit ? `${savedConfig.value.heap_memory_limit} GB` : '自动'
      const newMem = config.value.heap_memory_limit ? `${config.value.heap_memory_limit} GB` : '自动'
      changes.push(`堆内存上限已由 ${oldMem} 变更为 ${newMem}`)
    }
    if (isProxyDshChanged.value) {
      const isNowEnabled = Boolean(config.value.network_proxy?.trim()) && Boolean(config.value.proxy_dsh_runtime)
      changes.push(`DSH 服务进程代理已${isNowEnabled ? '启用' : '关闭'}`)
    }

    dialog.warning({
      title: '确认保存并重启核心服务？',
      content: `检测到${changes.join('，')}。保存设置后，系统将自动重启 DeepSeek Harness 后端进程以应用新配置。当前所有正在执行的任务可能会短暂中断，是否确认继续？`,
      positiveText: '保存并重启',
      negativeText: '取消',
      onPositiveClick: async () => {
        await executeSave()
      }
    })
    return
  }

  await executeSave()
}

// 取消修改
function handleReset() {
  configStore.resetConfig()
  formRef.value?.restoreValidation()
  message.info('已取消修改')
}

// 重置修复确认弹窗
function handleRepairCurrent() {
  const cleanPlugins = ref(true)
  dialog.warning({
    title: '确认重置修复？',
    content: () =>
      h('div', { class: 'space-y-3 pt-1 text-xs leading-relaxed text-slate-600 dark:text-slate-300' }, [
        h(
          'p',
          '此操作将终止当前服务，清空 DSH 运行环境并在线重装当前版本。模型 API 密钥、历史会话记录与系统设置将完整保留。是否确认继续？'
        ),
        h(
          'div',
          {
            class:
              'flex items-center justify-between gap-3 p-2.5 rounded-xl bg-slate-50 dark:bg-slate-800/60 border border-slate-200/70 dark:border-slate-700/70'
          },
          [
            h('div', { class: 'flex flex-col gap-0.5' }, [
              h('span', { class: 'font-medium text-slate-700 dark:text-slate-200' }, '清理已安装的第三方插件'),
              h(
                'span',
                { class: 'text-[11px] text-slate-400 dark:text-slate-500' },
                '建议开启以避免插件冲突；如需保留已安装插件请关闭'
              )
            ]),
            h(NSwitch, {
              value: cleanPlugins.value,
              size: 'small',
              'onUpdate:value': (val: boolean) => {
                cleanPlugins.value = val
              }
            })
          ]
        )
      ]),
    positiveText: '确认修复',
    negativeText: '取消',
    onPositiveClick: async () => {
      const res = await systemStore.sendAction('repair', { keep_plugins: !cleanPlugins.value })
      if (res.success) {
        message.success(res.message || '已开始重置修复…')
      } else {
        message.error(res.message || '重置修复失败')
      }
    }
  })
}
</script>
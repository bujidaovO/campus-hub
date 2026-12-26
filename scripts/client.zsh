# 在客户端终端执行 source scripts/client.zsh，仅在当前 zsh 中添加此函数。
campus_curl() {
  emulate -L zsh
  local endpoint="${1-}" json=''
  local cert="$HOME/Library/Application Support/campus-hub/tls/cert.pem"
  local use_bearer=0 bearer_token=''
  local -a args

  if [[ -z $endpoint || $endpoint == -h || $endpoint == --help ]]; then
    print -r -- '用法：campus_curl /路径 [-X GET|POST|PATCH] [--json 数据或@-] [--bearer] [-i]
  campus_curl /health
  campus_curl "/activities?page=1&page_size=2"
  campus_curl /register --json @-
  campus_curl /me --bearer
  campus_curl /activities --bearer --json @-
  campus_curl /activities/1 -X PATCH --bearer --json @-
--bearer 从第一行读取原始 Token（不回显），不要把 Token 写在命令中。若同时使用 @-，接着读取 JSON。
有 JSON 时默认 POST。含密码时用 @-，在提示后输入一行 JSON（不回显），也可从管道读取。
-i 显示响应头。HTTP 状态码输出到标准错误，便于单独处理响应正文。'
    return 0
  fi
  if [[ $endpoint != /* || $endpoint == //* || $endpoint == *[[:space:]#]* ]]; then
    print -u2 '请输入以单个 / 开头的接口路径，查询字符串请加引号。'
    return 2
  fi
  shift

  # 只接受测试所需的选项，避免额外的目标地址或关闭证书校验。
  while (( $# )); do
    case $1 in
      -X|--request)
        case ${2-} in
          GET|POST|PATCH) args+=(-X "$2") ;;
          *) print -u2 '请求方法应为 GET、POST 或 PATCH。'; return 2 ;;
        esac
        shift 2 ;;
      --json|-d|--data)
        if [[ -n $json || -z ${2-} || ( $2 == @* && $2 != @- ) ]]; then
          print -u2 '请提供一份 JSON 或用 @- 从标准输入读取。'
          return 2
        fi
        json=$2
        shift 2 ;;
      --bearer) use_bearer=1; shift ;;
      -i|--include) args+=(-i); shift ;;
      *) print -u2 '不支持该参数，请运行 campus_curl --help。'; return 2 ;;
    esac
  done

  if [[ ! -f $cert || ! -r $cert ]]; then
    print -u2 "无法读取本地服务器证书：$cert"
    return 1
  fi
  if (( use_bearer )); then
    [[ -t 0 ]] && print -nu2 '输入原始 Token（不回显），按回车发送：'
    IFS= read -rs bearer_token || [[ -n $bearer_token ]] || return 2
    [[ -t 0 ]] && print -u2
    if [[ $bearer_token == *[^a-zA-Z0-9_-]* || -z $bearer_token ]]; then
      print -u2 '请输入原始 Token，无需 Bearer 前缀。'
      return 2
    fi
    args+=(--header @/dev/fd/3)
  fi
  # -q 必须排在首位，防止用户的 .curlrc 改写本次请求。
  local -a request=(
    /usr/bin/curl -q --noproxy '*' --globoff --silent --show-error
    --connect-timeout 3 --max-time 30 --cacert "$cert"
    --write-out '%{stderr}HTTP %{http_code}\n'
    "${args[@]}" "https://127.0.0.1:8080$endpoint"
  )
  # 独立的管道 3 传递请求头，标准输入仍留给 JSON。两者都不出现在 curl 的进程参数里。
  if [[ -z $json ]]; then
    "${request[@]}"
  elif [[ $json == @- && ! -t 0 ]]; then
    "${request[@]}" --json @-
  else
    if [[ $json == @- ]]; then
      print -nu2 '输入一行 JSON（不回显），按回车发送：'
      IFS= read -rs json || { print -u2; return 1; }
      print -u2
    fi
    # 通过标准输入交给 curl，避免把正文放入 curl 的进程参数。
    print -rn -- "$json" | "${request[@]}" --json @-
  fi 3< <(print -r -- "Authorization: Bearer $bearer_token")
}

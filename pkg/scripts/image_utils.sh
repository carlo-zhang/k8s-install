# Override upstream
function image::log_info() { log_info $*; }
function image::log_warn() { log_warn $*; }
function image::log_erro() { log_erro $*; }
function image::images_list_handler() {
  local func_name=$1
  local stime=${SECONDS}
  while read -r line; do
    if save_multi_arch_images $line
    then
      continue
    fi
    if [ "$func_name" = "image::merge_multi_arch" ]; then
      sched::emit "${func_name} \"${line}\""
    else
      $func_name $line
    fi
  done <<<"$(cat "${OCI_PATH}/images.list")"
  sched::wait_all_tasks
  image::log_info "spend $((SECONDS - stime)) seconds"
}

function image::gen_images_list() {
  local offline_path=$1

  > "$offline_path/oci/images.list"
  for sub_path in $(ls -d $offline_path/*/ | grep -v 'multi-arch'); do
    if [ -f "$sub_path/images.list" ]; then
      awk '!/^$/ {print $2}' "$sub_path/images.list" >> "$offline_path/oci/images.list"
    fi
  done
}

function save_multi_arch_images(){
   local imageName=$1
   local image=""
   for image in "${CHECK_MULTI_ARCH_IMAGES[@]}"
   do
     if [[ "$imageName" == *"$image"* ]]; then
       return 0
     fi
   done
   return 1
}
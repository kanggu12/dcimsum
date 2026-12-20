#!/bin/sh
# Make the little of /sys, /proc and udev's properties that lsblk --sysroot reads, for a machine
# whose disks hold everything at once: two SSDs with a software mirror and LVM on it, a disk under
# encryption, and one with a file system straight on it. Then print what lsblk says of it.
# Run in a container: docker run --rm -i debian:13 sh -s -- json < tree.sh (or pairs).
r=/s; mkdir -p $r/sys/block $r/sys/dev/block $r/proc/self $r/dev/mapper $r/sys/devices/b
disk() { # name maj:min sectors rota
  d=$r/sys/devices/b/$1; mkdir -p $d/queue $d/holders $d/slaves $d/device; echo $2 > $d/dev; echo $3 > $d/size; echo $4 > $d/queue/rotational
  ln -s ../devices/b/$1 $r/sys/block/$1; ln -s ../../devices/b/$1 $r/sys/dev/block/$2; echo 512 > $d/queue/logical_block_size; echo 0 > $d/removable; echo 0 > $d/ro; }
part() { # disk part maj:min sectors no
  d=$r/sys/devices/b/$1/$2; mkdir -p $d/holders $d/slaves; echo $3 > $d/dev; echo $4 > $d/size; echo $5 > $d/partition; ln -s ../../devices/b/$1/$2 $r/sys/dev/block/$3; }
hold() { # under over : over stands on under
  for x in $r/sys/devices/b/$1 $r/sys/devices/b/*/$1; do [ ! -f $x/dev ] || u=$x; done; o=$r/sys/devices/b/$2; ln -s $o $u/holders/$2; ln -s $u $o/slaves/$1; }
dm() { mkdir -p $r/sys/devices/b/$1/dm; echo "$2" > $r/sys/devices/b/$1/dm/name; echo "$3" > $r/sys/devices/b/$1/dm/uuid; }
prop() { n=$1; shift; printf '%s\n' "$@" > $r/dev/$n; }
disk sda 8:0 1875385008 0; part sda sda1 8:1 1048576 1; part sda sda2 8:2 1874333696 2
disk sdb 8:16 1875385008 0; part sdb sdb1 8:17 1048576 1; part sdb sdb2 8:18 1874333696 2
disk nvme0n1 259:0 7501476528 0
disk sdc 8:32 35156656128 1
disk md0 9:0 1874069504 0; mkdir -p $r/sys/devices/b/md0/md; echo raid1 > $r/sys/devices/b/md0/md/level
hold sda2 md0; hold sdb2 md0
disk dm-0 253:0 209715200 0; dm dm-0 vg0-root LVM-aaa; hold md0 dm-0
disk dm-1 253:1 33554432 0; dm dm-1 vg0-swap LVM-bbb; hold md0 dm-1
disk dm-2 253:2 35156621312 1; dm dm-2 backup CRYPT-LUKS2-ccc-backup; hold sdc dm-2
disk loop0 7:0 200000 0; echo 1 > $r/sys/devices/b/loop0/ro
prop sda ID_MODEL=SSD960 ID_SERIAL_SHORT=EXSSD0001 ID_BUS=ata ID_WWN=0x5002538f00000001; prop sdb ID_MODEL=SSD960 ID_SERIAL_SHORT=EXSSD0002 ID_WWN=0x5002538f00000002
prop sda1 ID_FS_TYPE=vfat ID_FS_LABEL_ENC=EFI; prop sdb1 ID_FS_TYPE=vfat; prop sda2 ID_FS_TYPE=linux_raid_member; prop sdb2 ID_FS_TYPE=linux_raid_member
prop md0 ID_FS_TYPE=LVM2_member; prop mapper/vg0-root ID_FS_TYPE=xfs ID_FS_LABEL_ENC=root; prop dm-0 ID_FS_TYPE=xfs ID_FS_LABEL_ENC=root; prop dm-1 ID_FS_TYPE=swap; prop mapper/vg0-swap ID_FS_TYPE=swap
prop sdc ID_FS_TYPE=crypto_LUKS ID_SERIAL_SHORT=EXHDD0001; prop dm-2 ID_FS_TYPE=ext4 "ID_FS_LABEL_ENC=old\\x20backups"; prop mapper/backup ID_FS_TYPE=ext4 "ID_FS_LABEL_ENC=old\\x20backups"
prop nvme0n1 ID_FS_TYPE=ext4 ID_MODEL=NVME3840 ID_SERIAL_SHORT=EXNVM0001
cat > $r/proc/self/mountinfo <<'M'
22 1 253:0 / / rw,relatime shared:1 - xfs /dev/mapper/vg0-root rw
23 22 8:1 / /boot/efi rw,relatime shared:2 - vfat /dev/sda1 rw
24 22 259:0 / /scratch/a\040b rw,relatime shared:3 - ext4 /dev/nvme0n1 rw
25 22 253:2 / /srv/backup rw,relatime shared:4 - ext4 /dev/mapper/backup rw
M
printf 'Filename\tType\tSize\tUsed\tPriority\n/dev/mapper/vg0-swap partition 16777212 0 -2\n' > $r/proc/swaps
c=NAME,KNAME,TYPE,SIZE,MODEL,SERIAL,ROTA,TRAN,WWN,VENDOR,REV,HCTL,FSTYPE,LABEL,MOUNTPOINT
case $1 in
json) LC_ALL=C lsblk --sysroot $r -J -b -o $c ;;
pairs) LC_ALL=C lsblk --sysroot $r -P -b -o $c,PKNAME ;;
esac

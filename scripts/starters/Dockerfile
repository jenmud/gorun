# A server of each distribution, with an init, sshd and a user who may sudo, for test.sh.

FROM ubuntu:latest AS ubuntu
RUN apt-get update && apt-get install -y systemd-sysv openssh-server sudo && systemctl enable ssh

FROM debian:stable AS debian
RUN apt-get update && apt-get install -y systemd-sysv openssh-server sudo && systemctl enable ssh

FROM rockylinux/rockylinux:9-ubi-init AS rocky
RUN dnf install -y openssh-server sudo && systemctl enable sshd

FROM fedora:latest AS fedora
RUN dnf install -y systemd openssh-server sudo && systemctl enable sshd

FROM archlinux:base AS arch
RUN pacman -Syu --noconfirm openssh sudo && systemctl enable sshd

FROM alpine:latest AS alpine
RUN apk add --no-cache alpine-base openssh sudo && rc-update add sshd default \
	&& sed -i 's/^#*rc_sys=.*/rc_sys="docker"/; s/^#*rc_provide=.*/rc_provide="net loopback"/' /etc/rc.conf \
	&& sed -i '/getty/d' /etc/inittab
